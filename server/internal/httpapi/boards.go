package httpapi

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
	"sort"
	"strings"
)

type board struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Members map[string]string `json:"members"`
}

func boardClass(e evidence) string {
	switch e.Mode {
	case "remote":
		return "remote"
	case "onsite", "hybrid":
		switch e.Listed {
		case "yes":
			return "fortune"
		case "no":
			return "normal"
		}
	}
	return ""
}
func (w *workspace) boardCommand(op string, in command, jobs map[string]store.Job) (gin.H, error) {
	named := map[string]*board{}
	for _, b := range w.Boards {
		named[strings.ToLower(b.Name)] = b
	}
	switch op {
	case "list_boards":
		return gin.H{"boards": w.Boards, "revision": w.Revision, "precedence": []string{"manual", "Remote", "Fortune", "Normal"}}, nil
	case "create_board":
		name := strings.TrimSpace(in.Name)
		if name == "" || strings.EqualFold(name, "All") || named[strings.ToLower(name)] != nil {
			return nil, errString("board name reserved or already exists")
		}
		b := &board{newID("board_"), name, map[string]string{}}
		w.Boards[b.ID] = b
		w.Revision++
		return gin.H{"board": b}, nil
	case "preview_board_assignment", "assign_jobs_to_boards":
	default:
		return nil, errString("unsupported board operation")
	}
	ids := in.IDs
	group := []*board{named["remote"], named["fortune"], named["normal"]}
	r := w.Runs[in.RunID]
	if in.Rule {
		if r == nil || in.Remove || in.Board != "" {
			return nil, errString("classification requires a run")
		}
		for _, b := range group {
			if b == nil {
				return nil, errString("create Remote, Fortune and Normal first")
			}
		}
		if len(ids) == 0 {
			for id := range r.Rows {
				ids = append(ids, id)
			}
		}
	} else if w.Boards[in.Board] == nil || len(ids) == 0 {
		return nil, errString("board_id and job_ids required")
	}
	sort.Strings(ids)
	changed, missing, ambiguous, exceptions, conflicts := []string{}, []string{}, []string{}, []string{}, []string{}
	assignments := map[string]string{}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			ambiguous = append(ambiguous, id)
			continue
		}
		seen[id] = true
		if _, ok := jobs[id]; !ok {
			missing = append(missing, id)
			continue
		}
		b := w.Boards[in.Board]
		kind := "manual"
		if in.Rule {
			ds := r.Rows[id]
			if len(ds) == 0 {
				missing = append(missing, id)
				continue
			}
			kind = "rule"
			d := ds[len(ds)-1]
			b = named[boardClass(d.Evidence)]
			if d.Version != len(r.Briefs) {
				b = nil
			}
			pins := 0
			for _, other := range group {
				if other.Members[id] == "manual" {
					b = other
					pins++
					kind = "manual"
				}
			}
			if pins > 1 {
				conflicts = append(conflicts, id)
				continue
			}
			if b == nil {
				exceptions = append(exceptions, id)
				continue
			}
		}
		change := false
		if in.Remove {
			change = b.Members[id] != ""
			delete(b.Members, id)
		} else {
			assignments[id] = b.Name
			if b.Members[id] != kind {
				b.Members[id] = kind
				change = true
			}
			if in.Rule {
				for _, other := range group {
					if other != b && other.Members[id] == "rule" {
						delete(other.Members, id)
						change = true
					}
				}
			}
		}
		if change {
			changed = append(changed, id)
		}
	}
	token := digestOf([]any{w.Revision, ids, in.Board, in.Remove, in.Rule, in.RunID, assignments, changed, missing, ambiguous, exceptions, conflicts})
	res := gin.H{"preview": token, "assignments": assignments, "changed_ids": changed, "changed": len(changed), "unmatched": missing, "ambiguous": ambiguous, "exceptions": exceptions, "conflicts": conflicts, "unchanged": len(ids) - len(changed) - len(missing) - len(ambiguous) - len(exceptions) - len(conflicts)}
	if op == "assign_jobs_to_boards" {
		if token != in.Preview {
			return nil, errString("preview conflict; preview again")
		}
		if len(exceptions)+len(conflicts)+len(missing)+len(ambiguous) > 0 {
			return nil, errString("resolve preview exceptions first")
		}
		if len(changed) > 0 {
			w.Revision++
		}
	}
	return res, nil
}
func (s *Server) boardIDs(ctx context.Context, a, id string) (map[string]bool, error) {
	if id == "" || id == "all" {
		return nil, nil
	}
	ids := map[string]bool{}
	err := s.DB.Workflow(ctx, a, false, false, func(raw []byte, _ map[string]store.Job) ([]byte, []store.Job, error) {
		w, err := readWorkspace(raw)
		if err != nil {
			return nil, nil, err
		}
		b := w.Boards[id]
		if b == nil {
			return nil, nil, errString("board not found")
		}
		for id := range b.Members {
			ids[id] = true
		}
		return nil, nil, nil
	})
	return ids, err
}
