package httpapi

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

var focusKinds = []string{"timing", "deadline", "interview", "applied", "sent", "reply", "read", "update", "note", "route", "file", "draft", "packet", "reviewed", "snooze"}

type activity struct {
	Controller string `json:"controller_id,omitempty"`
	Kind       string `json:"kind"`
	Job        string `json:"job_id,omitempty"`
	Note       string `json:"note,omitempty"`
	URL        string `json:"url,omitempty"`
	Record     string `json:"record_id,omitempty"`
	At         string `json:"at,omitempty"`
	First      int    `json:"first,omitempty"`
	Next       int    `json:"next,omitempty"`
}
type focusRow struct {
	ID         string `json:"id"`
	Company    string `json:"company"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Stopped    bool   `json:"stopped"`
	URL        string `json:"url"`
	Source     string `json:"source,omitempty"`
	SourceKind string `json:"source_kind,omitempty"`
	Applied    string `json:"applied,omitempty"`
	Replied    bool   `json:"replied"`
	Interview  bool   `json:"interview"`
	Action     string `json:"action,omitempty"`
	Due        string `json:"due,omitempty"`
	Draft      bool   `json:"draft"`
	Packet     bool   `json:"packet"`
}

func (s *Server) focusAPI(c *gin.Context) {
	args := map[string]any{"job_id": c.Query("job_id")}
	write := c.Request.Method == "POST"
	if write && c.BindJSON(&args) != nil {
		return
	}
	data, err := s.focus(c, principalFrom(c), args, write)
	if err != nil {
		fail(c, 422, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, data)
}
func (s *Server) focus(c *gin.Context, p principal, args map[string]any, write bool) (gin.H, error) {
	ctx := c.Request.Context()
	var a activity
	if err := json.Unmarshal(mustJSON(args), &a); err != nil {
		return nil, err
	}
	var jobs []store.Job
	if a.Job != "" {
		j, err := s.DB.Job(ctx, p.AccountID, a.Job)
		if err != nil {
			return nil, errString("job not found")
		}
		jobs = []store.Job{j}
	}
	if write {
		a.Controller = p.ControllerID // Set only by the authenticated transport.
		if !canPatch(p.Role) {
			return nil, errString("job write permission required")
		}
		if a.Kind == "timing" {
			a = activity{Kind: a.Kind, Job: a.Job, First: a.First, Next: a.Next}
			if p.Role != "admin" || a.Job != "" || a.First < 10 || a.Next < 1 || a.First > 365 || a.Next > 365 {
				return nil, errString("admin required for timing, first 10–365 days, subsequent 1–365 days")
			}
		} else {
			if len(jobs) == 0 || jobs[0].Stopped {
				return nil, errString("select an active job")
			}
			if a.Kind == "packet" || a.Kind == "draft" || a.Kind == "snooze" {
				// Re-evaluate at commit time in case a reply arrived during bulk review.
				history, err := s.focusHistory(c, p.AccountID, a.Job)
				if err != nil {
					return nil, err
				}
				row := projectFocus(jobs[0], history.events[a.Job], history.first, history.next, time.Now().UTC())
				if !row.permits(a.Kind) {
					return nil, errString("job no longer eligible, refresh the board")
				}
			}
			if p.Auth == "mcp" && (a.Kind == "reply" || a.Kind == "sent" || a.Kind == "applied" || a.Kind == "read") && a.URL == "" && strings.TrimSpace(a.Record) == "" {
				return nil, errString("attach a source URL or provider record_id, or log an unconfirmed note")
			}
			if err := a.validate(time.Now().UTC()); err != nil {
				return nil, err
			}
		}
		e, err := s.DB.AddEvent(ctx, store.Event{AccountID: p.AccountID, JobID: a.Job, ActorRole: p.Role, Actor: p.Actor, TS: now(), Action: "focus." + a.Kind, Fields: mustJSON(a)})
		if err != nil {
			return nil, err
		}
		s.RT.Publish(p.AccountID, "job", gin.H{"action": e.Action, "id": a.Job})
		return gin.H{"event": e}, nil
	}
	if a.Job == "" {
		var err error
		jobs, _, _, err = s.DB.ListJobs(ctx, store.JobFilter{AccountID: p.AccountID, View: "card"})
		if err != nil {
			return nil, err
		}
	}
	history, err := s.focusHistory(c, p.AccountID, a.Job)
	if err != nil {
		return nil, err
	}
	first, next, byJob := history.first, history.next, history.events
	rows := make([]focusRow, 0, len(jobs))
	current := time.Now().UTC()
	for _, j := range jobs {
		rows = append(rows, projectFocus(j, byJob[j.ID], first, next, current))
	}
	out := gin.H{"jobs": rows, "first": first, "next": next, "admin": p.Role == "admin", "writable": canPatch(p.Role)}
	if a.Job != "" {
		out["events"] = byJob[a.Job]
		out["job"] = jobs[0]
	}
	return out, nil
}
func (a *activity) validate(current time.Time) error {
	valid := false
	for _, k := range focusKinds {
		if k == a.Kind {
			valid = true
		}
	}
	if !valid || len(a.Note) > 6000 || len(a.URL) > 2048 || len(a.Record) > 512 {
		return errString("invalid activity kind or length")
	}
	if a.URL != "" {
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Contains(a.URL, "\\") {
			return errString("use an original HTTPS link without credentials")
		}
		for k := range u.Query() {
			if strings.Contains(strings.ToLower(k), "token") || strings.EqualFold(k, "signature") {
				return errString("remove credentials from the link")
			}
		}
	}
	if (a.Kind == "file" || a.Kind == "route") && a.URL == "" {
		return errString("add a source URL")
	}
	if (a.Kind == "note" || a.Kind == "draft" || a.Kind == "packet") && strings.TrimSpace(a.Note) == "" {
		return errString("add text")
	}
	scheduled := a.Kind == "deadline" || a.Kind == "interview"
	if a.At == "" && !scheduled {
		a.At = current.Format(time.RFC3339)
	}
	t, err := time.Parse(time.RFC3339, a.At)
	if err != nil || (!scheduled && t.After(current)) {
		return errString("check the activity date and time")
	}
	a.At = t.UTC().Format(time.RFC3339)
	return nil
}

func projectFocus(j store.Job, events []store.Event, first, next int, current time.Time) focusRow {
	r := focusRow{ID: j.ID, Company: j.Company, Title: j.Title, Status: j.Status, Stopped: j.Stopped, URL: j.URL}
	if r.URL == "" {
		r.URL = j.ApplyURL
	}
	var applied, update, deadline, interview, reply, review, snooze, draft, sent time.Time
	if j.PendingListing() {
		deadline = store.Deadline(j.ExpiresAt)
	}
	latest := func(dst *time.Time, t time.Time) {
		if t.After(*dst) {
			*dst = t
		}
	}
	last := ""
	for _, e := range events {
		t, _ := time.Parse(time.RFC3339, e.TS)
		k := strings.TrimPrefix(e.Action, "focus.")
		if e.ToStatus != "" {
			if e.ToStatus == last {
				continue
			}
			last = e.ToStatus
			switch last {
			case "applied":
				k = "applied"
			case "chatting":
				k = "reply"
			case "interview":
				r.Interview = true
			case "waiting":
				k = "update"
			}
		} else {
			var a activity
			if json.Unmarshal(e.Fields, &a) != nil {
				continue
			}
			if a.URL != "" && (k == "reply" || k == "sent" || k == "applied" || k == "interview" || k == "deadline") {
				r.Source = a.URL
				r.SourceKind = k
			}
			if a.At != "" {
				t, _ = time.Parse(time.RFC3339, a.At)
			}
		}
		switch k {
		case "applied":
			latest(&applied, t)
		case "sent", "update":
			if k == "sent" {
				latest(&sent, t)
			}
			latest(&update, t)
		case "reply":
			latest(&reply, t)
			latest(&update, t)
			r.Replied = true
		case "reviewed":
			latest(&review, t)
		case "snooze":
			snooze = t
		case "deadline":
			deadline = t
		case "interview":
			interview = t
			r.Interview = true
		case "packet":
			r.Packet = true
		case "draft":
			draft = t
		}
	}
	if !applied.IsZero() {
		r.Applied = applied.Format(time.RFC3339)
	}
	r.Replied = r.Replied || j.Status == "chatting"
	r.Interview = r.Interview || j.Status == "interview" || j.Status == "offer"
	r.Draft = draft.After(update) && draft.After(applied) && draft.After(review)
	if j.Stopped || strings.HasPrefix(j.Status, "closed") || j.Status == "skipped" || j.Status == "rejected" || j.Status == "offer" {
		return r
	}

	switch {
	case j.Status == "expired" || j.PendingListing() && !deadline.IsZero() && !deadline.After(current) && applied.IsZero():
		r.Action = "Verify listing"
		if !deadline.IsZero() {
			r.Due = deadline.Format(time.RFC3339)
		}
	case deadline.After(current) && !deadline.After(current.AddDate(0, 0, 2)) && applied.IsZero() && j.Status != "applied":
		r.Action = "Expiring"
		r.Due = deadline.Format(time.RFC3339)
	case reply.After(review) && !sent.After(reply):
		r.Action = "Reply"
	case interview.After(current) && !interview.After(current.AddDate(0, 0, 2)):
		r.Action = "Prepare"
		r.Due = interview.Format(time.RFC3339)
	case j.Status == "apply_blocked":
		r.Action = "Blocked"
	case j.Status == "interview" && interview.IsZero() && review.IsZero():
		r.Action = "Prepare"
	case r.Draft:
		r.Action = "Review draft"
	case !applied.IsZero() && j.Status != "interview" && !interview.After(current):
		latest(&update, interview)
		due := applied.AddDate(0, 0, first)
		if update.After(applied) {
			latest(&due, update.AddDate(0, 0, next))
		}
		r.Due = due.Format(time.RFC3339)
		if !current.Before(due) {
			r.Action = "Follow up"
		}
	}
	if r.permits("snooze") && snooze.AddDate(0, 0, 1).After(current) {
		r.Action = "Snoozed"
		r.Due = snooze.AddDate(0, 0, 1).Format(time.RFC3339)
	}
	return r
}

func (r focusRow) permits(kind string) bool {
	switch kind {
	case "packet":
		switch r.Status {
		case "discovered", "enriching", "shortlisted", "apply_ready", "apply_blocked":
			return r.Action != "Verify listing" && !r.Stopped && !r.Packet && r.Applied == ""
		}
	case "draft":
		return r.Action == "Follow up"
	case "snooze":
		return r.Action == "Follow up" || r.Action == "Blocked" || r.Action == "Review draft"
	}
	return false
}

type focusHistory struct {
	first, next int
	events      map[string][]store.Event
}

// Store events arrive newest first. Fold them in insertion order so that
// a later settings change or deadline correction supersedes the old value.
func (s *Server) focusHistory(c *gin.Context, account, jobID string) (*focusHistory, error) {
	events, err := s.DB.FocusEvents(c.Request.Context(), account, jobID)
	if err != nil {
		return nil, err
	}
	byJob := map[string][]store.Event{}
	first, next := 10, 5
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Action == "focus.timing" {
			var t activity
			if json.Unmarshal(e.Fields, &t) == nil {
				first, next = t.First, t.Next
			}
			continue
		}
		if jobID != "" && e.JobID != jobID {
			continue
		}
		if !strings.HasPrefix(e.Action, "focus.") {
			var legacy struct {
				Status     string `json:"status"`
				Controller string `json:"controller_id"`
			}
			_ = json.Unmarshal(e.Fields, &legacy)
			if e.ToStatus == "" {
				e.ToStatus = legacy.Status
			}
			if e.ToStatus == "" || e.FromStatus == e.ToStatus {
				continue
			}
			e.Fields = nil
			if legacy.Controller != "" {
				e.Fields = mustJSON(activity{Controller: legacy.Controller})
			}
		}
		byJob[e.JobID] = append(byJob[e.JobID], e)
	}
	return &focusHistory{first, next, byJob}, nil
}
