package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) toolManageBoard(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if !canPatch(p.Role) || p.AccountID != grant.AccountID {
		return nil, errString("this role cannot manage boards")
	}
	ctx := c.Request.Context()
	name := strAny(args["name"])
	if err := store.ValidateTag(store.JobTag{Name: name, ValueType: "boolean"}); err != nil {
		return nil, err
	}
	action := strAny(args["action"])
	id := strAny(args["job_id"])
	switch action {
	case "save":
		if id != "" {
			return nil, errString("use pin to add a job")
		}
		r := store.BoardRules{Q: strings.TrimSpace(strAny(args["q"])), Tag: strAny(args["tag"]), Status: strAny(args["status"])}
		if v, ok := args["stopped"].(bool); ok {
			r.Stopped = &v
		}
		if r.Status != "" && !knownStatus(r.Status) {
			return nil, errString("unknown board status")
		}
		defs, err := s.DB.ListTagDefinitions(ctx, p.AccountID)
		if err != nil {
			return nil, err
		}
		foundTag := r.Tag == ""
		d := store.TagDefinition{Name: name, ValueType: "boolean", Board: &r}
		for _, existing := range defs {
			if existing.Name == r.Tag {
				foundTag = true
			}
			if existing.Name != name {
				continue
			}
			if existing.Board == nil {
				return nil, errString("name belongs to an ordinary tag")
			}
			if args["replace"] != true {
				return nil, errString("board exists; set replace=true to replace its filters")
			}
			d.ValueType = existing.ValueType
		}
		if !foundTag {
			return nil, errString("unknown filter tag; check list_job_tags")
		}
		if err := s.DB.SaveTagDefinition(ctx, p.AccountID, d); err != nil {
			return nil, err
		}
		s.invalidateJobs(c, p.AccountID)
		s.RT.Publish(p.AccountID, "job", gin.H{"action": "board", "name": name})
		return gin.H{"board": d}, nil
	case "pin", "unpin":
		if id == "" {
			return nil, errString("job_id is required")
		}
		for _, key := range []string{"q", "tag", "status", "stopped", "replace"} {
			if _, ok := args[key]; ok {
				return nil, errString("board filters only apply to save")
			}
		}
		if err := s.DB.SetBoardPin(ctx, p.AccountID, id, name, action == "pin"); err != nil {
			return nil, err
		}
		fields := gin.H{"board": name, "pinned": action == "pin"}
		_, _ = s.DB.AddEvent(ctx, store.Event{AccountID: p.AccountID, TS: now(), JobID: id, ActorRole: p.Role, Actor: p.Actor, Action: "patch", Fields: mustJSON(fields)})
		s.invalidateJobs(c, p.AccountID)
		s.RT.Publish(p.AccountID, "job", gin.H{"action": "patch", "id": id})
		_, matched, _, err := s.DB.ListJobs(ctx, store.JobFilter{AccountID: p.AccountID, Board: name, IDs: []string{id}, View: "card", Limit: 1})
		if err != nil {
			return nil, errString("pin changed; verify membership with list_jobs")
		}
		fields["member"] = matched == 1
		fields["job_id"] = id
		return fields, nil
	default:
		return nil, errString("action must be save, pin or unpin")
	}
}
