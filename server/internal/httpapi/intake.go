package httpapi

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) huntIntake(c *gin.Context, accountID, role, lane string) string {
	profile := ""
	flags := agentflow.IntakeFlags{}
	var facts []agentflow.RankedFact
	if accountID != "" {
		obj, err := s.Blobs.Get(c.Request.Context(), accountID, candidateKey)
		switch {
		case err == nil:
			profile = string(obj.Content)
		case errors.Is(err, blob.ErrNotFound):
		default:
			flags.ProfileUnavailable = true
		}
		loaded, loadErr := s.rankedFacts(c, accountID, "", "", agentflow.NormalizeLane(firstText(role, lane)))
		if loadErr != nil {
			flags.MemoryUnavailable = true
		} else {
			facts = loaded
		}
	}
	return agentflow.FormatIntake(role, lane, profile, facts, flags)
}

func (s *Server) withIntake(c *gin.Context, grant agentflow.Grant, role, lane, body string) (intake, wrapped string) {
	intake = s.huntIntake(c, grant.AccountID, role, lane)
	body = strings.TrimSpace(body)
	if body == "" {
		return intake, intake
	}
	return intake, intake + "\n\n" + body
}

func (s *Server) skillWithIntake(c *gin.Context, grant agentflow.Grant, skill store.Skill) gin.H {
	intake, body := s.withIntake(c, grant, skill.Role, skill.Role, skill.Body)
	skill.Body = body
	return gin.H{"skill": skill, "intake": intake}
}

func sessionLane(session agentflow.AgentSession) string {
	if len(session.Lanes) == 1 {
		return session.Lanes[0]
	}
	if session.Track != "" {
		return session.Track
	}
	if len(session.Lanes) > 0 {
		return session.Lanes[0]
	}
	return ""
}

func firstText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
