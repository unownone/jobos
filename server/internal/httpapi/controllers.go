package httpapi

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

// Delegation reports are activity within an authenticated session. They never
// create a user, a grant, a credential or a durable worker profile.
const workerLease = 30 * time.Minute

func workerCutoff() string { return time.Now().UTC().Add(-workerLease).Format(time.RFC3339) }

type controllerEntry struct {
	Action  string `json:"action"`
	Session string `json:"session_id"`
	Worker  string `json:"worker_id,omitempty"`
	Run     string `json:"run_id,omitempty"`
	Task    string `json:"task,omitempty"`
	Name    string `json:"name,omitempty"`
	Outcome string `json:"outcome"`
	Job     string `json:"job_id,omitempty"`
	Actor   string `json:"actor"`
	At      string `json:"at"`
}

func (s *Server) controllerAPI(c *gin.Context) {
	p := principalFrom(c)
	if p.Role != "admin" {
		fail(c, 403, "admin only")
		return
	}
	data, err := s.controllers(c, p.AccountID, "")
	if err != nil {
		fail(c, 500, "could not load controller history")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, data)
}

func (s *Server) controllers(c *gin.Context, account, only string) (gin.H, error) {
	out := []map[string]any{}
	for _, row := range s.flow().Controllers(account) {
		id := strAny(row["id"])
		if only != "" && id != only {
			continue
		}
		history, err := s.DB.ControllerEvents(c.Request.Context(), account, id, workerCutoff())
		if err != nil {
			return nil, err
		}
		sessions, _ := row["sessions"].(map[string]bool)
		workers, audit := historyForSessions(history, sessions, time.Now().UTC())
		for _, child := range row["children"].([]map[string]any) {
			workers = append(workers, gin.H(child))
		}
		delete(row, "sessions")
		delete(row, "children")
		row["workers"] = workers
		row["audit"] = audit
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool { return strAny(out[i]["last_used_at"]) > strAny(out[j]["last_used_at"]) })
	return gin.H{"controllers": out}, nil
}

// Newest observation wins. A completed, expired or disconnected worker remains
// attributable in the audit without continuing to occupy an active slot.
func controllerHistory(events []store.Event, session string, now time.Time) ([]gin.H, []controllerEntry) {
	return historyForSessions(events, map[string]bool{session: true}, now)
}
func historyForSessions(events []store.Event, sessions map[string]bool, now time.Time) ([]gin.H, []controllerEntry) {
	workers := []gin.H{}
	audit := []controllerEntry{}
	seen := map[string]bool{}
	for _, event := range events {
		var entry controllerEntry
		if json.Unmarshal(event.Fields, &entry) != nil {
			continue
		}
		if len(audit) < 100 {
			audit = append(audit, entry)
		}
		if entry.Action != "report_worker" || !sessions[entry.Session] || entry.Session == "" || seen[entry.Worker] {
			continue
		}
		seen[entry.Worker] = true
		stamp, err := time.Parse(time.RFC3339, entry.At)
		if err != nil || !stamp.Add(workerLease).After(now) || entry.Outcome != "running" && entry.Outcome != "blocked" {
			continue
		}
		workers = append(workers, gin.H{"id": entry.Worker, "name": entry.Name, "task": entry.Task, "status": entry.Outcome, "run_id": entry.Run, "job_id": entry.Job, "at": entry.At})
	}
	return workers, audit
}

func (s *Server) saveControllerEntry(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, entry controllerEntry) error {
	entry.Session = session.ID
	entry.Actor = firstText(session.AgentName, grant.ClientName)
	entry.At = now()
	_, err := s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: grant.AccountID, JobID: entry.Job, TS: entry.At, ActorRole: "agent", Actor: entry.Actor, Action: "controller." + grant.ID, Note: entry.Action, Fields: mustJSON(entry)})
	return err
}

func (s *Server) reportWorker(c *gin.Context, g agentflow.Grant, session agentflow.AgentSession, args map[string]any) (gin.H, error) {
	if session.GrantID != g.ID || session.AccountID != g.AccountID || session.Status != "active" {
		return nil, errString("active controller session required")
	}
	e := controllerEntry{Action: "report_worker", Worker: strAny(args["worker_id"]), Job: strAny(args["job_id"]), Run: strAny(args["loop_id"]), Name: strings.TrimSpace(strAny(args["name"])), Task: strings.TrimSpace(strAny(args["task"])), Outcome: strAny(args["status"])}
	switch e.Outcome {
	case "running", "blocked", "completed", "failed", "cancelled":
	default:
		return nil, errString("invalid worker status")
	}
	if e.Worker == "" {
		if e.Name == "" || e.Task == "" || e.Outcome != "running" {
			return nil, errString("start a worker with name, task and running status")
		}
		e.Worker = newID("wrk_")
		if e.Run == "" {
			e.Run = newID("run_")
		} else if loop, ok := s.flow().LoopByID(e.Run); !ok || loop.SessionID != session.ID || loop.Status == "ended" {
			return nil, errString("active loop from this session required")
		}
		if e.Job != "" {
			if _, err := s.DB.Job(c.Request.Context(), g.AccountID, e.Job); err != nil {
				return nil, errString("unknown job")
			}
		}
	} else {
		history, err := s.DB.ControllerEvents(c.Request.Context(), g.AccountID, g.ID, workerCutoff())
		if err != nil {
			return nil, err
		}
		workers, _ := controllerHistory(history, session.ID, time.Now().UTC())
		found := false
		for _, w := range workers {
			if w["id"] != e.Worker {
				continue
			}
			found = true
			e.Name = strAny(w["name"])
			e.Job = strAny(w["job_id"])
			e.Run = strAny(w["run_id"])
			if e.Task == "" {
				e.Task = strAny(w["task"])
			}
			break
		}
		if !found {
			return nil, errString("unknown, expired or finished worker in this session")
		}
	}
	if len(e.Name) > 120 || len(e.Task) > 400 {
		return nil, errString("use a short name and task summary")
	}
	if err := s.saveControllerEntry(c, g, session, e); err != nil {
		return nil, err
	}
	return gin.H{"worker_id": e.Worker, "run_id": e.Run, "status": e.Outcome, "lease_minutes": 30}, nil
}
