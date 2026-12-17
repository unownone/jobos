package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
)

// resolveMCPGrant accepts OAuth access tokens (jhmcp_at_…). Hub API keys are
// for REST only; MCP answers 401 so the client starts the OAuth flow.
func (s *Server) resolveMCPGrant(c *gin.Context, token string) (agentflow.Grant, string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return agentflow.Grant{}, "invalid_token"
	}
	if strings.HasPrefix(token, "jh_") {
		return agentflow.Grant{}, "invalid_token"
	}
	grant, reason, err := s.flow().GrantForAccess(token)
	if err != nil {
		return agentflow.Grant{}, "storage_error"
	}
	if reason == "" {
		return grant, ""
	}
	return agentflow.Grant{}, "invalid_token"
}

func (s *Server) principalFromGrant(c *gin.Context, grant agentflow.Grant) (principal, error) {
	if grant.UserID == "" {
		return principal{}, errString("grant has no user")
	}
	user, err := s.DB.User(c.Request.Context(), grant.UserID)
	if err != nil {
		return principal{}, err
	}
	if user.DisabledAt != "" {
		return principal{}, errString("user disabled")
	}
	p := principalFromUser(user, "mcp", "")
	p.SessionID = grant.SessionID
	return p, nil
}

func mcpWWWAuthenticate(origin string) string {
	return `Bearer realm="jobos", resource_metadata="` + origin + `/.well-known/oauth-protected-resource/mcp", scope="jobos"`
}

func (s *Server) mcpUnauthorized(c *gin.Context, reason string) {
	origin := strings.TrimRight(s.publicURL(c), "/")
	c.Header("WWW-Authenticate", mcpWWWAuthenticate(origin))
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusUnauthorized, gin.H{"error": reason})
}
