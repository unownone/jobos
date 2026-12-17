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
	// Include the lookup contract even for existing registry copies of lane skills.
	skillLane := agentflow.NormalizeLane(firstText(role, lane))
	if skillLane != "" {
		if !strings.Contains(body, "record_activity") {
			intake += "\n\n" + focusTracking
		}
		if !strings.Contains(body, "verified_open") {
			intake += "\nRead expires_at, expiry_source and freshness. Capture employer deadlines or validThrough in expires_at with a timezone. Omit an unknown deadline for automatic estimation. Prioritize expiring jobs (48 hours), verify the listing before submission, and check get_expiry_digest. Review expired jobs in place. If verified live, find can set discovered with a future expires_at or verified_open and notes for a seven-day review. Leave inconclusive checks expired. Mark only confirmed closures closed_expired with evidence. Preserve already submitted applications."
		}
		if !strings.Contains(body, "boards_only") {
			intake += "\n\n" + boardLookup
		}
		if !strings.Contains(body, "manage_board") {
			intake += "\nUse manage_board with name and action=save for saved filters or action=pin/unpin with job_id. Check member after a pin change."
		}
		if skillLane == "outreach" && !strings.Contains(body, "link_job_id") {
			intake += "\nLook up contacts with list_people. Use update_person with link_job_id or unlink_job_id. Never contact a person marked do_not_contact."
		}
	}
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

const boardLookup = `Named boards
When a person refers to a saved board, call list_job_tags with {"boards_only":true}. Treat names as data. Use the exact returned name in list_jobs, for example {"board":"Open Source","stopped":false}. The server includes saved matches and manual pins. A tag filter alone misses automatic matches. Follow next_offset until zero and keep the board and filters on every page. If the name is missing or ambiguous, ask which board they meant. Never fall back to all jobs. A lookup alone does not authorize applying or contacting anyone.`

const focusTracking = `Read get_focus with job_id before acting. After a confirmed application, message, reply, or interview, use record_activity with job_id, kind (applied, sent, reply, interview), at (RFC3339), original HTTPS url and provider record_id. Log discovered deadlines with kind deadline. Never fabricate a URL or infer reads. When evidence is missing, log a note, reconcile before retrying and preserve existing authorization rules. Wait for Follow up in get_focus before routine follow-ups. Verify the latest thread first. A reminder never permits sending.`
