package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) listTagDefinitions(c *gin.Context) {
	p := principalFrom(c)
	tags, err := s.DB.ListTagDefinitions(c.Request.Context(), p.AccountID)
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	if tags == nil {
		tags = []store.TagDefinition{}
	}
	c.JSON(http.StatusOK, gin.H{"tags": tags})
}
func (s *Server) createTagDefinition(c *gin.Context) {
	p := principalFrom(c)
	if !canPatch(p.Role) {
		fail(c, 403, "this role cannot manage tags")
		return
	}
	var d store.TagDefinition
	if err := c.ShouldBindJSON(&d); err != nil {
		fail(c, 400, "invalid tag definition")
		return
	}
	if d.Board != nil {
		d.Board.Q = strings.TrimSpace(d.Board.Q)
		if d.Board.Status != "" && !knownStatus(d.Board.Status) {
			fail(c, 422, "unknown board status")
			return
		}
	}
	if err := store.ValidateTag(store.JobTag{Name: d.Name, ValueType: d.ValueType}); err != nil {
		fail(c, 422, err.Error())
		return
	}
	if err := s.DB.SaveTagDefinition(c.Request.Context(), p.AccountID, d); err != nil {
		if errors.Is(err, store.ErrConflict) {
			fail(c, 409, "tag already exists with a different type")
		} else {
			fail(c, 500, err.Error())
		}
		return
	}
	if d.Board != nil {
		s.invalidateJobs(c, p.AccountID)
	}
	c.JSON(http.StatusCreated, gin.H{"tag": d})
}
func (s *Server) setJobTags(c *gin.Context) {
	p := principalFrom(c)
	if !canPatch(p.Role) {
		fail(c, 403, "this role cannot manage tags")
		return
	}
	j, err := s.DB.Job(c.Request.Context(), p.AccountID, c.Param("id"))
	if err != nil {
		fail(c, 404, "job not found")
		return
	}
	if j.Stopped && p.Role != "admin" {
		fail(c, 409, "job is stopped")
		return
	}
	var body struct {
		Tags []store.JobTag `json:"tags"`
	}
	if err = c.ShouldBindJSON(&body); err != nil || body.Tags == nil {
		fail(c, 422, "tags must be an array")
		return
	}
	if err = s.DB.SetJobTags(c.Request.Context(), p.AccountID, j.ID, body.Tags); err != nil {
		fail(c, 422, err.Error())
		return
	}
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: p.AccountID, TS: now(), JobID: j.ID, ActorRole: p.Role, Actor: p.Actor, Action: "patch", Fields: mustJSON(gin.H{"tags": body.Tags})})
	s.invalidateJobs(c, p.AccountID)
	s.RT.Publish(p.AccountID, "job", gin.H{"action": "patch", "id": j.ID})
	c.JSON(http.StatusOK, gin.H{"tags": body.Tags})
}
