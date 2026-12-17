package httpapi

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
	"time"
)

type partition struct {
	Owner     string    `json:"owner"`
	Worker    string    `json:"worker"`
	Epoch     int       `json:"epoch"`
	Heartbeat time.Time `json:"heartbeat"`
	Until     time.Time `json:"until"`
	Cursor    string    `json:"cursor"`
	Done      bool      `json:"done"`
	Failure   string    `json:"failure"`
	Attempts  int       `json:"attempts"`
	Retry     time.Time `json:"retry_after"`
}
type run struct {
	ID     string                `json:"run_id"`
	Target int                   `json:"target"`
	Scope  gin.H                 `json:"scope"`
	Briefs []brief               `json:"briefs"`
	Parts  map[string]*partition `json:"partitions"`
	Rows   map[string][]decision `json:"rows"`
	Seen   int                   `json:"leads_seen"`
	State  string                `json:"state"`
	Reason string                `json:"reason"`
	Last   string                `json:"last_write"`
	Events []string              `json:"events"`
}

func (r *run) pending(d decision) bool {
	return d.Version != len(r.Briefs) || d.Status == "discovered" || d.Status == "enriching"
}

// Only the source owning an unfinished decision must remain claimable.
func (r *run) hasPending(source string) bool {
	for _, history := range r.Rows {
		d := history[len(history)-1]
		if d.Evidence.Source == source && r.pending(d) {
			return true
		}
	}
	return false
}

func (r *run) summary(t time.Time) gin.H {
	counts := map[string]int{"leads_seen": r.Seen, "unique_saved": len(r.Rows), "duplicates": r.Seen - len(r.Rows), "reviewed": 0, "apply_ready": 0, "conditional": 0, "skipped": 0, "pending": 0}
	pending := []string{}
	for id, ds := range r.Rows {
		d := ds[len(ds)-1]
		if r.pending(d) {
			pending = append(pending, id)
			continue
		}
		counts["reviewed"]++
		if d.Status == "shortlisted" {
			counts["conditional"]++
		} else {
			counts[d.Status]++
		}
	}
	counts["pending"] = len(pending)
	active := map[string]string{}
	remaining := 0
	for name, p := range r.Parts {
		if !p.Done {
			remaining++
			if p.Until.After(t) && r.State == "running" {
				active[name] = p.Worker
			}
		}
	}
	state := r.State
	if state == "running" && len(active) == 0 {
		state = "queued"
	}
	return gin.H{"run_id": r.ID, "scope": r.Scope, "brief": r.Briefs[len(r.Briefs)-1], "version": len(r.Briefs), "state": state, "reason": r.Reason, "last_write": r.Last, "counts": counts, "target": r.Target, "target_met": counts["apply_ready"] >= r.Target, "active": active, "partitions": r.Parts, "remaining": remaining, "pending_ids": pending, "review_complete": len(pending) == 0 && remaining == 0 && state == "finished"}
}
func (r *run) release() {
	for _, p := range r.Parts {
		p.Until = time.Time{}
	}
}
func (w *workspace) runCommand(op, account, actor string, in command, jobs map[string]store.Job, t time.Time) (gin.H, []store.WorkflowMutation, error) {
	if op == "list_runs" {
		list := []gin.H{}
		for _, r := range w.Runs {
			list = append(list, r.summary(t))
		}
		return gin.H{"runs": list}, nil, nil
	}
	if op == "start_run" {
		if in.Target < 1 || len(in.Sources) == 0 || !in.Brief.valid() {
			return nil, nil, errString("target, locked brief and approved sources required")
		}
		r := &run{ID: newID("run_"), State: "queued", Target: in.Target, Scope: gin.H{"operations": []string{"research", "stage", "review"}, "submit": false, "send": false, "recommend_after_review": true, "sources": in.Sources}, Briefs: []brief{in.Brief}, Parts: map[string]*partition{}, Rows: map[string][]decision{}, Last: t.Format(time.RFC3339Nano)}
		for _, src := range in.Sources {
			if src == "" || r.Parts[src] != nil {
				return nil, nil, errString("unique source partitions required")
			}
			r.Parts[src] = &partition{}
		}
		w.Runs[r.ID] = r
		return r.summary(t), nil, nil
	}
	r := w.Runs[in.RunID]
	if r == nil {
		return nil, nil, errString("run not found in workspace")
	}
	if op == "get_run" {
		res := r.summary(t)
		res["events"] = r.Events
		if in.JobID != "" {
			res["history"] = r.Rows[in.JobID]
			res["briefs"] = r.Briefs
		}
		return res, nil, nil
	}
	if r.State == "cancelled" || r.State == "finished" && op != "revise_run" {
		return nil, nil, errString("terminal run")
	}
	var dirty []store.WorkflowMutation
	p := r.Parts[in.Source]
	switch op {
	case "pause_run", "cancel_run", "revise_run", "resume_run":
		r.release()
		switch op {
		case "cancel_run":
			r.State = "cancelled"
			r.Reason = "stopped_by_user"
		case "pause_run":
			r.State = "paused"
			r.Reason = "paused_by_user"
		case "resume_run":
			if r.State == "running" || r.State == "queued" {
				return nil, nil, errString("already open; claim expired partitions directly")
			}
			r.State = "queued"
			r.Reason = ""
			for _, part := range r.Parts {
				part.Failure = ""
				part.Attempts = 0
				part.Retry = time.Time{}
			}
		case "revise_run":
			if !in.Brief.valid() {
				return nil, nil, errString("complete revised brief required")
			}
			r.Briefs = append(r.Briefs, in.Brief)
			r.State = "queued"
			r.Reason = ""
			for _, part := range r.Parts {
				part.Done = false
				part.Failure = ""
				part.Retry = time.Time{}
			}
		}
	default:
		if r.State != "queued" && r.State != "running" || p == nil || p.Done || p.Retry.After(t) {
			return nil, nil, errString("partition unavailable")
		}
		if op == "claim_partition" {
			if p.Until.After(t) || in.Worker == "" {
				return nil, nil, errString("unavailable or worker missing")
			}
			p.Owner = actor
			p.Worker = in.Worker
			p.Epoch++
			p.Failure = ""
			r.State = "running"
		} else if p.Owner != actor || p.Epoch != in.Epoch || !p.Until.After(t) {
			return nil, nil, errString("lease expired or superseded; reclaim")
		}
		p.Heartbeat = t
		p.Until = t.Add(2 * time.Minute)
		switch op {
		case "claim_partition", "heartbeat_partition":
		case "checkpoint_run":
			if in.Stage != "" && in.Stage != "discovered" && in.Stage != "enriching" {
				return nil, nil, errString("invalid stage")
			}
			if in.Failure != "" && (len(in.Records) > 0 || in.Done) {
				return nil, nil, errString("checkpoint failure cannot include unconfirmed writes")
			}
			if in.Failure != "" {
				p.Failure = in.Failure
				p.Attempts++
				p.Until = time.Time{}
				if in.Failure == "transient" && p.Attempts <= 3 {
					p.Retry = t.Add(time.Second << uint(p.Attempts-1))
				} else {
					r.release()
					r.State = "blocked"
					r.Reason = "resolve source error then resume"
					if in.Failure == "oauth_409" {
						r.Reason = "reconnect connector then resume"
					}
				}
				break
			}
			for _, e := range in.Records {
				if e.Source != in.Source || e.Checked.IsZero() || e.Checked.After(t.Add(time.Minute)) {
					return nil, nil, errString("approved source and checked_at required")
				}
				j := e.job(account)
				j.CreatedAt = t.Format(time.RFC3339)
				if j.Company == "" || j.Title == "" || j.ReqID == "" && j.ApplyURL == "" && j.URL == "" {
					return nil, nil, errString("missing job identity")
				}
				incoming := j
				found := false
				for _, existing := range jobs {
					if store.SameOpening(existing, incoming) {
						if found {
							return nil, nil, errString("ambiguous requisition")
						}
						found = true
						j = existing
					}
				}
				ds := r.Rows[j.ID]
				if len(ds) > 0 {
					prev := ds[len(ds)-1]
					e.FirstSeen = prev.Evidence.FirstSeen
					if prev.Version == len(r.Briefs) && prev.Status != "discovered" && prev.Status != "enriching" && !in.Reclassify {
						r.Seen++
						continue
					}
					if prev.Version == len(r.Briefs) && in.Reclassify && !e.Checked.After(prev.Evidence.Checked) {
						return nil, nil, errString("stale evidence")
					}
				} else {
					e.FirstSeen = t.Format(time.RFC3339)
				}
				if len(ds) == 0 || in.Stage == "discovered" {
					r.Seen++
				}
				status, reason := review(r.Briefs[len(r.Briefs)-1], e, t)
				if in.Stage == "discovered" || in.Stage == "enriching" {
					status = in.Stage
					reason = "pending_review"
				}
				if e.ExpiresAt != "" {
					end := store.Deadline(e.ExpiresAt)
					if end.IsZero() {
						return nil, nil, errString("invalid expires_at")
					}
					j.ExpiresAt = end.Format(time.RFC3339)
					j.ExpirySource = "employer"
				}
				if e.Quality == "original" {
					j.PostedAt = e.Published
				}
				j.SetExpiry(t)
				if j.Freshness == "stale" {
					status = "expired"
					reason = "listing_expired"
				}
				if e.Check == "closed" {
					status = "closed_expired"
					reason = "employer_closed"
					j.ExpiresAt = t.UTC().Format(time.RFC3339)
					j.ExpirySource = "employer"
				}
				r.Rows[j.ID] = append(ds, decision{len(r.Briefs), status, reason, e})
				if !found || discoveryLane[j.Status] && j.Status != "closed_expired" && (j.Status != "expired" || status == "closed_expired") {
					if e.Mode != "" && e.Mode != "unknown" {
						j.Remote = e.Mode
					}
					if e.City != "" {
						j.Location = e.City
					}

					from := j.Status
					j.Status = status
					j.UpdatedAt = t.Format(time.RFC3339Nano)
					if e.Apply != "" {
						j.ApplyURL = e.Apply
					}
					if e.Req != "" {
						j.ReqID = e.Req
					}
					jobs[j.ID] = j
					action := "patch"
					if !found {
						action = "create"
					}
					event := store.Event{AccountID: account, JobID: j.ID, TS: j.UpdatedAt, ActorRole: "discovery", Actor: actor, Action: action, FromStatus: from, ToStatus: j.Status, Fields: mustJSON(gin.H{"run_id": r.ID, "source": in.Source, "version": len(r.Briefs), "reason": reason})}
					dirty = append(dirty, store.WorkflowMutation{Job: j, Event: event})
				}
			}
			p.Attempts = 0
			p.Failure = ""
			if in.Cursor != "" {
				p.Cursor = in.Cursor
			}
			if in.Done && !r.hasPending(in.Source) {
				p.Done = true
				p.Until = time.Time{}
				summary := r.summary(t)
				if summary["remaining"] == 0 && summary["counts"].(map[string]int)["pending"] == 0 {
					r.State = "finished"
					r.Reason = "queue_reviewed"
					if in.Exhausted {
						r.Reason = "sources_exhausted"
					}
					if summary["target_met"] == true {
						r.Reason = "target_met"
					}
				}
			}
		default:
			return nil, nil, errString("unsupported operation")
		}
	}
	r.Last = t.Format(time.RFC3339Nano)
	r.Events = append(r.Events, fmt.Sprintf("%s %s %s %s %s", r.Last, actor, op, in.Source, in.Key))
	return r.summary(t), dirty, nil
}
func (b brief) valid() bool {
	return b.City != "" && b.Country != "" && b.Days > 0 && b.ProfileVersion != ""
}
