package httpapi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

const agentInstructions = "You are connected to jobOS as one agent. You are not stuck in a single lane. " +
	"The human observes, shares insights, and steers. You do the work. " +
	"Auth is OAuth for this MCP (access 10 minutes, refresh 30 days). Do not paste Hub API keys into MCP. " +
	"Every agent and subagent must initialize its own session. Call identify with your name and the track you chose (discovery, application, outreach, or maintenance). " +
	"Subagents pass parent with the lead name. Call it again with the same name when you switch tracks. Do not open a second MCP connection for another track. " +
	"Routing is advisory. Check get_capabilities. Use list_runs and get_run for durable discovery. Board requests use native tools only. Never submit or send without take_action_permit. Call get_started. On a human message, call route_ask first. If enter_loop, start that loop. If ask_user, ask the question and wait. If specific, use the tool. " +
	"Report capabilities honestly: browser only if you can drive a browser here, email only if a mailbox is connected. " +
	"Find and apply need a browser. Outreach needs email. Before a lane, call evaluate_lane. If can is false, stop and tell the human what is missing. " +
	"Call start_loop when a track run begins. It returns a recipe. You execute that recipe. You decide every If. Load only the skill that recipe step names. " +
	"Keep calling next_loop after every step and after breaks, with status running, done, or blocked. " +
	"Each tick: read ranked memory, write the key fact (or memory_report nothing_new), then follow the recipe. " +
	"Call end_loop when the run is done. If end_loop returns ask_user, ask the human with this client's native question UI " +
	"whether to skillify that new portal or apply flow — do not answer for them — then call end_loop with their answer. " +
	"If end_loop returns nudge, tell the human and do not start the next loop until they agree. " +
	"Find uses the Indeed MCP when adopted; if it needs a login, ask, then keep searching public pages. " +
	"Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF. " +
	"Use get_resume with job_id for the approved attachment. For optional Resume-AI tailoring, read_skill resume-tailor only after selection. " +
	"If the candidate is not onboarded, stop and tell the human to finish /onboarding. Do not invent one. " +
	"When use_skills is set, read_skill that playbook before the task. " +
	"Be eager. When a skill is picked up, lock its run brief before the first search, submit, or send. " +
	"The profile is the base and memory overrides the same field: how many, type, countries, time, counts, and values. " +
	"Say the filled values. Ask only what is still open or what the human wants to change. " +
	"A field they already named is locked. Then start. " +
	"Manage saved boards with manage_board. Use list_job_tags with boards_only=true and list_jobs with board. Use update_person to link or unlink a job. " +
	"Keep one controller name across tracks. Use report_worker for temporary delegated work and finish each worker. Never identify a worker as a separate controller. Operate exclusively through these MCP tools."

func (s *Server) flow() *agentflow.Flow {
	if s.Flow == nil {
		s.Flow = agentflow.New()
	}
	return s.Flow
}

func (s *Server) mountAgent(r *gin.Engine) {
	r.GET("/.well-known/oauth-authorization-server", s.oauthMetadata)
	r.GET("/.well-known/oauth-protected-resource", s.oauthProtected)
	r.GET("/.well-known/oauth-protected-resource/mcp", s.oauthProtected)
	r.POST("/oauth/register", s.oauthRegister)
	r.GET("/oauth/register", methodNotAllowed("POST"))
	r.GET("/oauth/authorize", s.oauthAuthorizeGet)
	r.POST("/oauth/token", s.oauthToken)
	r.GET("/oauth/token", methodNotAllowed("POST"))
	r.POST("/mcp", s.mcpPost)
	r.GET("/mcp", s.mcpGet)
	r.DELETE("/mcp", s.mcpDelete)

	r.GET("/connect", s.connectPage)
	admin := r.Group("/")
	admin.Use(s.requireAuth)
	admin.POST("/oauth/authorize", s.oauthAuthorizePost)
	admin.GET("/api/agent/status", s.agentStatus)
	admin.POST("/api/agent/steers", s.agentSteer)
	admin.POST("/api/agent/grants/:id/revoke", s.agentRevoke)
}

func (s *Server) oauthMetadata(c *gin.Context) {
	origin := strings.TrimRight(s.publicURL(c), "/")
	c.JSON(http.StatusOK, gin.H{
		"issuer": origin, "authorization_endpoint": origin + "/oauth/authorize",
		"token_endpoint": origin + "/oauth/token", "registration_endpoint": origin + "/oauth/register",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none", "client_secret_post", "client_secret_basic"},
		"authorization_response_iss_parameter_supported": true,
		"scopes_supported":                               []string{"jobos"},
	})
}

func (s *Server) oauthProtected(c *gin.Context) {
	origin := strings.TrimRight(s.publicURL(c), "/")
	c.JSON(http.StatusOK, gin.H{
		"resource": origin + "/mcp", "authorization_servers": []string{origin},
		"bearer_methods_supported": []string{"header"}, "scopes_supported": []string{"jobos"},
		"resource_documentation": origin + "/connect",
	})
}

func (s *Server) oauthRegister(c *gin.Context) {
	var body struct {
		ClientName string   `json:"client_name"`
		Redirects  []string `json:"redirect_uris"`
		Method     string   `json:"token_endpoint_auth_method"`
	}
	if err := c.BindJSON(&body); err != nil {
		return
	}
	out, err := s.flow().RegisterClient(body.ClientName, body.Method, body.Redirects)
	if err != nil {
		if errors.Is(err, agentflow.ErrOAuthStorage) {
			oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
			return
		}
		oauthFail(c, 400, "invalid_client_metadata", err.Error())
		return
	}
	c.JSON(http.StatusCreated, out)
}

//go:embed oauth_consent.html
var consentHTML string

var consentPage = template.Must(template.New("consent").Parse(consentHTML))

func (s *Server) oauthAuthorizeGet(c *gin.Context) {
	p, err := s.authenticate(c)
	if err != nil {
		next := c.Request.URL.RequestURI()
		c.Redirect(http.StatusFound, "/login?next="+url.QueryEscape(next))
		return
	}
	if p.Role != "admin" {
		c.Data(http.StatusForbidden, "text/html; charset=utf-8", []byte("<p>Only the admin can connect an agent.</p>"))
		return
	}
	client, ok, err := s.flow().Client(c.Query("client_id"))
	if err != nil {
		oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
		return
	}
	redirectURI := c.Query("redirect_uri")
	if !ok || !containsStr(client.Redirects, redirectURI) {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte("<p>Unknown client or redirect URI.</p>"))
		return
	}
	if !strings.EqualFold(c.Query("code_challenge_method"), "S256") || c.Query("code_challenge") == "" || c.Query("state") == "" {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte("<p>PKCE S256, a code challenge, and state are required.</p>"))
		return
	}
	scope, scopeErr := normalizeOAuthScope(c.Query("scope"))
	if scopeErr != "" {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte("<p>"+htmlEscape(scopeErr)+"</p>"))
		return
	}
	resource := strings.TrimRight(c.Query("resource"), "/")
	if resource != "" && resource != strings.TrimRight(s.publicURL(c), "/")+"/mcp" {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte("<p>This authorization is only for /mcp.</p>"))
		return
	}
	if s.flow().Consented(p.UserID, client.ID, scope) {
		code, err := s.flow().IssueCode(c.Query("client_id"), p.AccountID, p.UserID, redirectURI, c.Query("code_challenge"))
		if err != nil {
			oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
			return
		}
		c.Redirect(http.StatusFound, agentflow.WithQuery(redirectURI, map[string]string{"code": code, "state": c.Query("state"), "iss": strings.TrimRight(s.publicURL(c), "/")}))
		return
	}
	csrf := random(18)
	s.writeOAuthCSRF(c, csrf)
	// Chrome applies the consent page's form-action policy to the 302 that
	// carries the code back to the OAuth client. 'self' does not include it.
	if src := cspFormSource(redirectURI); src != "" {
		c.Header("Content-Security-Policy", s.contentSecurityPolicy(c, src))
	}
	var page bytes.Buffer
	err = consentPage.Execute(&page, gin.H{
		"Name": client.Name, "Host": redirectHost(redirectURI), "Warn": agentflow.ImpersonatesClient(client.Name) && !agentflow.KnownClientCallbacksAllowed(client.Name, []string{redirectURI}),
		"CSRF": csrf, "ID": c.Query("client_id"), "Redirect": redirectURI,
		"Challenge": c.Query("code_challenge"), "State": c.Query("state"), "Scope": scope,
	})
	if err != nil {
		oauthFail(c, http.StatusInternalServerError, "server_error", "Unable to render consent")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", page.Bytes())
}

func normalizeOAuthScope(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "jobos", ""
	}
	for _, part := range strings.Fields(raw) {
		if part != "jobos" {
			return "", "invalid_scope"
		}
	}
	return "jobos", ""
}

func redirectHost(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Host == "" {
		return uri
	}
	return parsed.Host
}

func (s *Server) oauthAuthorizePost(c *gin.Context) {
	s.clearOAuthCSRF(c)
	p := principalFrom(c)
	if p.Role != "admin" {
		oauthFail(c, 403, "access_denied", "admin session required")
		return
	}
	body := map[string]string{}
	if strings.Contains(c.GetHeader("Content-Type"), "application/json") {
		var raw map[string]string
		if err := c.BindJSON(&raw); err != nil {
			return
		}
		body = raw
	} else {
		_ = c.Request.ParseForm()
		for key, values := range c.Request.PostForm {
			if len(values) > 0 {
				body[key] = values[0]
			}
		}
	}
	client, ok, err := s.flow().Client(body["client_id"])
	if err != nil {
		oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
		return
	}
	if !ok || !containsStr(client.Redirects, body["redirect_uri"]) || !agentflow.RedirectURIAllowed(body["redirect_uri"]) {
		oauthFail(c, 400, "invalid_request", "unknown client or redirect_uri")
		return
	}
	if !strings.EqualFold(body["code_challenge_method"], "S256") || body["code_challenge"] == "" || body["state"] == "" {
		oauthFail(c, 400, "invalid_request", "PKCE S256 and state are required")
		return
	}
	if body["decision"] == "deny" {
		c.Redirect(http.StatusFound, agentflow.WithQuery(body["redirect_uri"], map[string]string{"error": "access_denied", "state": body["state"], "iss": strings.TrimRight(s.publicURL(c), "/")}))
		return
	}
	if body["decision"] != "approve" {
		oauthFail(c, 400, "invalid_request", "decision must be approve or deny")
		return
	}
	scope, scopeErr := normalizeOAuthScope(body["scope"])
	if scopeErr != "" {
		oauthFail(c, 400, "invalid_scope", scopeErr)
		return
	}
	s.flow().RememberConsent(p.UserID, client.ID, scope)
	code, err := s.flow().IssueCode(body["client_id"], p.AccountID, p.UserID, body["redirect_uri"], body["code_challenge"])
	if err != nil {
		oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
		return
	}
	c.Redirect(http.StatusFound, agentflow.WithQuery(body["redirect_uri"], map[string]string{"code": code, "state": body["state"], "iss": strings.TrimRight(s.publicURL(c), "/")}))
}

func (s *Server) oauthToken(c *gin.Context) {
	_ = c.Request.ParseForm()
	form := map[string]string{}
	if strings.Contains(c.GetHeader("Content-Type"), "application/json") {
		_ = c.ShouldBindJSON(&form)
	}
	for key, values := range c.Request.PostForm {
		if len(values) > 0 && form[key] == "" {
			form[key] = values[0]
		}
	}
	basicID, basicSecret, hasBasic := c.Request.BasicAuth()
	if hasBasic {
		if decoded, err := url.QueryUnescape(basicID); err == nil {
			basicID = decoded
		}
		if decoded, err := url.QueryUnescape(basicSecret); err == nil {
			basicSecret = decoded
		}
		basicID = strings.TrimSpace(basicID)
	}
	formClientID := strings.TrimSpace(form["client_id"])
	formSecret := form["client_secret"]
	if hasBasic && formClientID != "" && basicID != formClientID {
		oauthFail(c, 401, "invalid_client", "client_id mismatch")
		return
	}
	clientID := formClientID
	if hasBasic {
		clientID = basicID
	}
	if s.authLocked(c, "token", clientID) {
		c.Header("Retry-After", "60")
		oauthFail(c, 429, "temporarily_unavailable", "too many attempts")
		return
	}
	client, ok, err := s.flow().Client(clientID)
	if err != nil {
		oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
		return
	}
	authOK := false
	if ok {
		switch client.AuthMethod {
		case "client_secret_basic":
			authOK = hasBasic && formSecret == "" && s.flow().SecretOK(client, basicSecret)
		case "client_secret_post":
			authOK = !hasBasic && s.flow().SecretOK(client, formSecret)
		case "none":
			authOK = !hasBasic || (basicSecret == "" && formSecret == "")
		}
	}
	if !ok || !authOK {
		s.noteAuthFailure(c, "token", clientID)
		oauthFail(c, 401, "invalid_client", "unknown client")
		return
	}
	var issued map[string]any
	switch strings.TrimSpace(form["grant_type"]) {
	case "authorization_code":
		issued, err = s.flow().ExchangeCode(form["code"], client.ID, form["redirect_uri"], form["code_verifier"])
	case "refresh_token":
		issued, err = s.flow().Refresh(form["refresh_token"], client.ID)
	default:
		oauthFail(c, 400, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	if err != nil {
		if !errors.Is(err, agentflow.ErrInvalidGrant) {
			oauthFail(c, http.StatusInternalServerError, "server_error", "OAuth storage unavailable")
			return
		}
		s.noteAuthFailure(c, "token", clientID)
		oauthFail(c, 400, "invalid_grant", "code or refresh token was rejected")
		return
	}
	s.clearAuthFailures(c, "token", clientID)
	delete(issued, "grant_id")
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, issued)
}

func (s *Server) mcpPost(c *gin.Context) {
	token := bearerToken(c)
	grant, reason := s.resolveMCPGrant(c, token)
	if reason != "" {
		if reason == "storage_error" {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "OAuth storage unavailable"})
			return
		}
		s.mcpUnauthorized(c, reason)
		return
	}
	raw, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"jsonrpc": "2.0", "error": gin.H{"code": -32700, "message": "parse error"}})
		return
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"jsonrpc": "2.0", "error": gin.H{"code": -32700, "message": "parse error"}})
		return
	}
	batch, batchMode := payload.([]any)
	messages := []any{payload}
	if batchMode {
		messages = batch
	}
	headerSession := strings.TrimSpace(c.GetHeader("Mcp-Session-Id"))
	needsSession := false
	for _, item := range messages {
		msg, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strAny(msg["method"]) != "initialize" {
			needsSession = true
		}
	}
	if needsSession && headerSession == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mcp-Session-Id is required"})
		return
	}
	var session agentflow.AgentSession
	if needsSession {
		var ok bool
		session, ok = s.flow().Session(headerSession)
		if !ok || session.Status != "active" || session.GrantID != grant.ID || session.AccountID != grant.AccountID {
			c.JSON(404, gin.H{"error": "session not found"})
			return
		}
	} else {
		session = s.flow().NewSession(grant)
	}
	grant.SessionID = session.ID
	var replies []any
	for _, item := range messages {
		msg, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if reply := s.handleRPC(c, grant, &session, msg); reply != nil {
			replies = append(replies, reply)
		}
	}
	c.Header("Mcp-Session-Id", session.ID)
	c.Header("Cache-Control", "no-store")
	if len(replies) == 0 {
		c.Status(http.StatusAccepted)
		return
	}
	if batchMode {
		c.JSON(http.StatusOK, replies)
		return
	}
	c.JSON(http.StatusOK, replies[0])
}

func (s *Server) mcpGet(c *gin.Context) {
	_, reason := s.resolveMCPGrant(c, bearerToken(c))
	if reason != "" {
		if reason == "storage_error" {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "OAuth storage unavailable"})
			return
		}
		s.mcpUnauthorized(c, reason)
		return
	}
	c.Header("Allow", "POST, DELETE")
	c.JSON(http.StatusMethodNotAllowed, gin.H{"error": "use POST for MCP"})
}

func (s *Server) mcpDelete(c *gin.Context) {
	grant, reason := s.resolveMCPGrant(c, bearerToken(c))
	if reason != "" {
		if reason == "storage_error" {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "OAuth storage unavailable"})
			return
		}
		s.mcpUnauthorized(c, reason)
		return
	}
	supplied := strings.TrimSpace(c.GetHeader("Mcp-Session-Id"))
	session, ok := s.flow().Session(supplied)
	if !ok || session.GrantID != grant.ID || session.Status != "active" {
		c.JSON(404, gin.H{"error": "session not found"})
		return
	}
	s.flow().EndSession(grant.AccountID, supplied)
	s.auditRPC(c, session, "disconnect", "ok", false)
	c.Status(http.StatusNoContent)
}

func (s *Server) connectPage(c *gin.Context) {
	p, err := s.authenticate(c)
	if err != nil {
		if wantsHTML(c) {
			c.Redirect(http.StatusFound, "/login?next="+url.QueryEscape("/connect"))
			return
		}
		fail(c, 401, "missing credentials")
		return
	}
	if p.Role != "admin" {
		fail(c, 403, "admin only")
		return
	}
	c.Set("principal", p)
	origin := strings.TrimRight(s.publicURL(c), "/")
	page := "<!doctype html><title>Connect</title><h1>Connect an agent</h1><p>MCP URL</p><code>" + htmlEscape(origin+"/mcp") + "</code>" +
		"<p>Register at " + htmlEscape(origin+"/oauth/register") + ", then approve the client on this Hub.</p>"
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}

func (s *Server) agentStatus(c *gin.Context) {
	p := principalFrom(c)
	if p.Role != "admin" {
		fail(c, 403, "admin only")
		return
	}
	state := s.candidateState(c, p.AccountID)
	origin := strings.TrimRight(s.publicURL(c), "/")
	live := s.flow().LiveStatus(p.AccountID)
	c.JSON(http.StatusOK, gin.H{
		"mcp_url": origin + "/mcp", "instructions": agentInstructions,
		"prompts":             []string{"get started", "find jobs", "apply jobs", "outreach jobs"},
		"candidate_onboarded": state["onboarded"], "grants": live["grants"],
		"connected":   live["connections"].(int) > 0,
		"connections": live["connections"], "working": live["working"],
		"uses": s.flow().AccountUses(p.AccountID), "steers": s.flow().Steers(p.AccountID),
	})
}

func (s *Server) agentSteer(c *gin.Context) {
	p := principalFrom(c)
	if p.Role != "admin" {
		fail(c, 403, "admin only")
		return
	}
	var body struct {
		Body      string `json:"body"`
		SessionID string `json:"session_id"`
	}
	if err := c.BindJSON(&body); err != nil {
		return
	}
	steer, err := s.flow().AddSteer(p.AccountID, p.UserID, body.Body, body.SessionID)
	if err != nil {
		fail(c, 422, err.Error())
		return
	}
	c.JSON(http.StatusCreated, steer)
}

func (s *Server) agentRevoke(c *gin.Context) {
	p := principalFrom(c)
	if p.Role != "admin" {
		fail(c, 403, "admin only")
		return
	}
	if !s.flow().Revoke(p.AccountID, c.Param("id")) {
		fail(c, 404, "grant not found")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleRPC(c *gin.Context, grant agentflow.Grant, session *agentflow.AgentSession, msg map[string]any) (reply any) {
	method := strAny(msg["method"])
	id := msg["id"]
	params, _ := msg["params"].(map[string]any)
	if params == nil {
		params = map[string]any{}
	}
	action := method
	if method == "tools/call" {
		action = strAny(params["name"])
		if id == nil {
			action = "unknown_tool"
		}
	}
	if method != "tools/call" && method != "tools/list" && method != "initialize" && method != "ping" && method != "notifications/initialized" {
		action = "unknown_method"
	}
	defer func() {
		result, _ := reply.(gin.H)
		payload, _ := result["result"].(gin.H)
		outcome := "ok"
		if result["error"] != nil || payload["isError"] == true {
			outcome = "error"
		}
		work := method == "tools/call" && outcome == "ok" && id != nil
		switch action {
		case "identify", "poll_events", "heartbeat", "get_started", "whoami", "route_ask", "ask_session_lanes":
			work = false
		}
		s.auditRPC(c, *session, action, outcome, work)
		if method == "tools/call" && id != nil {
			s.captureMCPTool(grant, action, outcome)
		}
	}()
	if strings.HasPrefix(method, "notifications/") || (id == nil && method != "initialize") {
		return nil
	}
	switch method {
	case "initialize":
		name := ""
		track := ""
		if info, ok := params["clientInfo"].(map[string]any); ok {
			name = strings.TrimSpace(strAny(info["name"]))
		}
		if meta, ok := params["_meta"].(map[string]any); ok {
			if jobos, ok := meta["jobos"].(map[string]any); ok {
				if n := strings.TrimSpace(strAny(jobos["name"])); n != "" {
					name = n
				}
				track = strings.TrimSpace(strAny(jobos["track"]))
			}
		}
		if name != "" {
			// Provisional label only. identify replaces the working agent so
			// clientInfo.name is not a second presence row.
			s.flow().SetLabel(session.ID, name)
			session.Label = name
			if track != "" {
				session.Track = track
			}
			s.flow().UpdateSession(*session)
		}
		version := strAny(params["protocolVersion"])
		if version != "2025-11-25" && version != "2025-06-18" && version != "2025-03-26" && version != "2024-11-05" {
			version = "2025-03-26"
		}
		return gin.H{"jsonrpc": "2.0", "id": id, "result": gin.H{
			"protocolVersion": version, "capabilities": gin.H{"tools": gin.H{"listChanged": false}},
			"serverInfo": gin.H{"name": "jobos", "version": "1.0.0"}, "instructions": agentInstructions,
		}}
	case "ping":
		return gin.H{"jsonrpc": "2.0", "id": id, "result": gin.H{}}
	case "tools/list":
		return gin.H{"jsonrpc": "2.0", "id": id, "result": gin.H{"tools": annotateTools(advertisedTools(c.Query("tools")))}}
	case "tools/call":
		name := strAny(params["name"])
		args, _ := params["arguments"].(map[string]any)
		if msg := validateToolArgs(name, args); msg != "" {
			if strings.HasPrefix(msg, "unknown tool ") {
				action = "unknown_tool"
			}
			return gin.H{"jsonrpc": "2.0", "id": id, "error": gin.H{"code": -32602, "message": msg}}
		}
		return gin.H{"jsonrpc": "2.0", "id": id, "result": s.callTool(c, grant, session, name, args)}
	default:
		return gin.H{"jsonrpc": "2.0", "id": id, "error": gin.H{"code": -32601, "message": "method not found: " + method}}
	}
}

func (s *Server) callTool(c *gin.Context, grant agentflow.Grant, session *agentflow.AgentSession, name string, args map[string]any) gin.H {
	if args == nil {
		args = map[string]any{}
	}
	fresh, ok := s.flow().Session(session.ID)
	if !ok || fresh.Status != "active" {
		return toolResult(gin.H{"error": "session ended"}, true)
	}
	*session = fresh
	if session.AgentName == "" && name == "get_started" {
		return toolResult(gin.H{"instruction": "Call identify with your own name and track, then retry get_started."}, false)
	}
	if session.AgentName == "" && name != "identify" {
		return toolResult(gin.H{"error": "Call identify with your own name before using tools."}, true)
	}
	c.Set("mcp_actor", session.AgentName)
	var payload any
	var err error
	switch name {
	case "get_controllers":
		p, e := s.principalFromGrant(c, grant)
		if e != nil || p.AccountID != grant.AccountID {
			err = errString("account mismatch")
			break
		}
		only := grant.ID
		if p.Role == "admin" {
			only = ""
		}
		payload, err = s.controllers(c, grant.AccountID, only)
	case "report_worker":
		payload, err = s.reportWorker(c, grant, *session, args)
	case "get_started":
		payload = s.toolStarted(c, grant, *session, args)
	case "route_ask":
		payload = agentflow.RouteAsk(strAny(args["text"]))
	case "identify":
		claimed, e := s.flow().Claim(session.ID, strings.TrimSpace(strAny(args["name"])), strings.TrimSpace(strAny(args["parent"])), strings.TrimSpace(strAny(args["track"])))
		if e != nil {
			err = e
		} else {
			*session = claimed
			payload = s.toolIdentify(session, grant, args)
		}
	case "ask_session_lanes":
		payload = gin.H{"lanes": session.Lanes, "instruction": "Use only when route_ask says ask_user. Ask the question and wait. Then set_session_lanes from the human's answer."}
	case "set_session_lanes":
		payload, err = s.toolSetLanes(session, args)
	case "report_capabilities":
		payload = s.toolCaps(session, args)
	case "evaluate_lane":
		payload = agentflow.EvaluateLane(viewOf(*session), strAny(args["lane"]))
	case "start_loop":
		payload, err = s.toolStartLoop(c, grant, *session, strAny(args["lane"]))
	case "next_loop":
		payload, err = s.toolNextLoop(c, grant, *session, args)
	case "end_loop":
		payload, err = s.toolEndLoop(c, grant, *session, args)
	case "read_skill":
		payload, err = s.toolReadSkill(c, grant, *session, strAny(args["skill"]))
	case "record_use":
		payload, err = s.toolRecordUse(c, grant, *session, strAny(args["kind"]), strAny(args["name"]))
	case "read_steers":
		payload = gin.H{"steers": s.flow().Steers(grant.AccountID)}
	case "recall_memory":
		payload, err = s.toolRecall(c, grant, args)
	case "write_memory":
		payload, err = s.toolWriteMemory(c, grant, *session, args)
	case "manage_board":
		payload, err = s.toolManageBoard(c, grant, args)
	case "list_job_tags":
		var defs []store.TagDefinition
		defs, err = s.DB.ListTagDefinitions(c.Request.Context(), grant.AccountID)
		if args["boards_only"] == true {
			boards := []store.TagDefinition{}
			for _, d := range defs {
				if d.Board != nil {
					boards = append(boards, d)
				}
			}
			defs = boards
		}
		if defs == nil {
			defs = []store.TagDefinition{}
		}
		payload = gin.H{"tags": defs}
	case "define_job_tag":
		d := store.TagDefinition{Name: strAny(args["name"]), ValueType: strAny(args["value_type"])}
		if err = gateLane(*session, "find"); err == nil {
			err = store.ValidateTag(store.JobTag{Name: d.Name, ValueType: d.ValueType})
		}
		if err == nil {
			err = s.DB.SaveTagDefinition(c.Request.Context(), grant.AccountID, d)
		}
		payload = gin.H{"tag": d}
	case "set_job_tags":
		if err = gateLane(*session, agentflow.NormalizeLane(strAny(args["lane"]))); err == nil {
			var tags []store.JobTag
			raw, e := json.Marshal(args["tags"])
			if e != nil {
				err = e
			} else {
				err = json.Unmarshal(raw, &tags)
			}
			if err == nil && tags == nil {
				err = errString("tags must be an array")
			}
			id := strAny(args["id"])
			if err == nil {
				var job store.Job
				job, err = s.DB.Job(c.Request.Context(), grant.AccountID, id)
				if err == nil && job.Stopped {
					err = errString("job is stopped")
				}
			}
			if err == nil {
				err = s.DB.SetJobTags(c.Request.Context(), grant.AccountID, id, tags)
			}
			if err == nil {
				_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: grant.AccountID, TS: now(), JobID: id, ActorRole: "agent", Action: "patch", Fields: mustJSON(gin.H{"tags": tags})})
				s.invalidateJobs(c, grant.AccountID)
				s.RT.Publish(grant.AccountID, "job", gin.H{"action": "patch", "id": id})
			}
			payload = gin.H{"tags": tags}
		}
	case "get_focus", "record_activity":
		var p principal
		p, err = s.principalFromGrant(c, grant)
		if err == nil && p.AccountID != grant.AccountID {
			err = errString("account mismatch")
		}
		if err == nil {
			if session.AgentName != "" {
				p.Actor = session.AgentName
			}
			p.ControllerID = grant.ID
			payload, err = s.focus(c, p, args, name == "record_activity")
		}
	case "get_expiry_digest":
		var digest expiryDigest
		digest, err = s.digest(c.Request.Context(), grant.AccountID, time.Now().UTC())
		payload = gin.H{"expiring": digest.Expiring, "expired": digest.Expired, "window_hours": 3, "browser_settings_url": strings.TrimRight(s.publicURL(c), "/") + "/board?expiry=1"}
	case "list_jobs":
		payload, err = s.toolListJobs(c, grant, args)
	case "get_job":
		payload, err = s.toolGetJob(c, grant, strAny(args["id"]))
	case "create_job":
		payload, err = s.toolCreateJob(c, grant, *session, args)
	case "normalize_hit":
		payload, err = s.toolNormalizeHit(args)
	case "update_job":
		payload, err = s.toolUpdateJob(c, grant, *session, args)
	case "list_people":
		payload, err = s.toolPeople(c, grant, args)
	case "create_person":
		payload, err = s.toolCreatePerson(c, grant, args)
	case "get_person":
		payload, err = s.toolGetPerson(c, grant, strAny(args["id"]))
	case "update_person":
		payload, err = s.toolUpdatePerson(c, grant, args)
	case "delete_job":
		payload, err = s.toolDeleteJob(c, grant, strAny(args["id"]))
	case "stop_job":
		payload, err = s.toolStopJob(c, grant, args)
	case "pause_job":
		payload, err = s.toolPauseResumeJob(c, grant, strAny(args["id"]), true)
	case "resume_job":
		payload, err = s.toolPauseResumeJob(c, grant, strAny(args["id"]), false)
	case "get_action_approval_link":
		job, e := s.DB.Job(c.Request.Context(), grant.AccountID, strAny(args["id"]))
		action := strAny(args["action"])
		if e != nil || approvedKind(job, action) == "" {
			err = errString("job unavailable or ineligible for approval")
			break
		}
		query := url.Values{"job_id": {job.ID}, "approve": {action}, "revision": {approvalRevision(job, action)}}
		payload = gin.H{"authorized": false, "review_url": strings.TrimRight(s.publicURL(c), "/") + "/board?" + query.Encode(), "instruction": "Give this link to the human. Only the signed-in administrator can approve. Do not open or confirm on their behalf."}
	case "take_action_permit":
		var p principal
		p, err = s.principalFromGrant(c, grant)
		if err == nil {

			payload, err = s.issuePermit(c, p, args)
		}
	case "queue_push":
		payload, err = s.toolQueuePush(c, grant, args)
	case "queue_claim":
		payload, err = s.toolQueueClaim(c, grant, args)
	case "queue_ack":
		payload, err = s.toolQueueAck(c, grant, strAny(args["id"]), true)
	case "queue_nack":
		payload, err = s.toolQueueAck(c, grant, strAny(args["id"]), false)
	case "queue_mine":
		payload, err = s.toolQueueList(c, grant, true)
	case "queue_list":
		payload, err = s.toolQueueList(c, grant, false)
	case "get_candidate":
		payload, err = s.toolGetCandidate(c, grant)
	case "candidate_status":
		payload = s.candidateState(c, grant.AccountID)
	case "list_skills":
		payload, err = s.toolListSkills(c, grant, args)
	case "get_skill":
		payload, err = s.toolGetSkill(c, grant, strAny(args["id"]))
	case "list_mcps":
		payload, err = s.toolListMCPs(c, grant)
	case "get_mcp":
		payload, err = s.toolGetMCP(c, grant, strAny(args["id"]))
	case "list_memory":
		payload, err = s.toolRecall(c, grant, args)
	case "delete_memory":
		payload, err = s.toolDeleteMemory(c, grant, strAny(args["id"]))
	case "solidify_memory":
		payload, err = s.toolSolidifyMemory(c, grant, strAny(args["id"]))
	case "list_events":
		payload, err = s.toolListEvents(c, grant, args)
	case "heartbeat":
		payload, err = s.toolHeartbeat(c, grant, args)
	case "whoami":
		payload, err = s.toolWhoami(c, grant)
	case "onboarding":
		payload, err = s.toolOnboarding(c, grant)
	case "meta":
		payload, err = s.toolMeta(c, grant)
	case "list_agents":
		payload, err = s.toolListAgents(c, grant)
	case "create_agent":
		payload, err = s.toolCreateAgent(c, grant, args)
	case "rotate_agent_key":
		payload, err = s.toolRotateAgentKey(c, grant, strAny(args["id"]))
	case "disable_agent":
		payload, err = s.toolDisableAgent(c, grant, strAny(args["id"]))
	case "put_candidate":
		payload, err = s.toolPutCandidate(c, grant, args)
	case "resume_connect", "resume_source", "resume_variant":
		var p principal
		p, err = s.principalFromGrant(c, grant)
		if err == nil && p.AccountID != grant.AccountID {
			err = errString("wrong account")
		}
		if err == nil {
			payload, err = s.resumeAction(c, p, name, args)
		}
	case "get_resume":
		payload, err = s.toolGetResume(c, grant, args)
	case "put_resume":
		payload, err = s.toolPutResume(c, grant, args)
	case "memory_pods":
		payload, err = s.toolMemoryPods(c, grant)
	case "patch_memory":
		payload, err = s.toolPatchMemory(c, grant, args)
	case "move_memory":
		payload, err = s.toolMoveMemory(c, grant, args)
	case "list_presence":
		payload, err = s.toolListPresence(c, grant)
	case "get_presence":
		payload, err = s.toolGetPresence(c, grant, strAny(args["user_id"]))
	case "create_message":
		payload, err = s.toolCreateMessage(c, grant, args)
	case "list_messages":
		payload, err = s.toolListMessages(c, grant, args)
	case "read_message":
		payload, err = s.toolReadMessage(c, grant, strAny(args["id"]))
	case "create_skill":
		payload, err = s.toolCreateSkill(c, grant, args)
	case "patch_skill":
		payload, err = s.toolPatchSkill(c, grant, args)
	case "fork_skill":
		payload, err = s.toolForkSkill(c, grant, strAny(args["id"]))
	case "create_recording":
		payload, err = s.toolCreateRecording(c, grant, args)
	case "list_recordings":
		payload, err = s.toolListRecordings(c, grant, args)
	case "get_recording":
		payload, err = s.toolGetRecording(c, grant, strAny(args["id"]))
	case "proctor_recording":
		payload, err = s.toolSetRecording(c, grant, strAny(args["id"]), "", args)
	case "promote_recording":
		payload, err = s.toolSetRecording(c, grant, strAny(args["id"]), "promoted", args)
	case "decline_recording":
		payload, err = s.toolSetRecording(c, grant, strAny(args["id"]), "declined", args)
	case "hygiene":
		payload, err = s.toolHygiene(c, grant)
	case "vacuum":
		payload, err = s.toolVacuum(c, grant)
	case "import_jobs":
		payload, err = s.toolImportJobs(c, grant, args)
	case "export_ledger":
		payload, err = s.toolExportLedger(c, grant)
	case "skills_zip":
		payload, err = s.toolSkillsZip(c, grant)
	case "rebuild_pack":
		payload, err = s.toolRebuildPack(c, grant)
	case "dashboard":
		payload, err = s.toolDashboard(c, grant)
	case "list_users":
		payload, err = s.toolListUsers(c, grant, args)
	case "seed_registry":
		payload, err = s.toolSeedRegistry(c, grant)
	case "add_token_burn":
		payload, err = s.toolAddTokenBurn(c, grant, args)
	case "list_token_burns":
		payload, err = s.toolListTokenBurns(c, grant, args)
	case "token_burn_summary":
		payload, err = s.toolTokenBurnSummary(c, grant)
	case "a2a_directory":
		payload, err = s.toolA2ADirectory(c, grant)
	case "list_peers":
		payload, err = s.toolListPeers(c, grant)
	case "create_peer":
		payload, err = s.toolCreatePeer(c, grant, args)
	case "send_peer":
		payload, err = s.toolSendPeer(c, grant, args)
	case "poll_events":
		payload, err = s.toolPollEvents(c, grant, args)
	default:
		var p principal
		p, err = s.principalFromGrant(c, grant)
		if err == nil && !workflowAllowed(p.Role, name) {
			err = errString("insufficient role")
		}
		if err == nil {
			payload, err = s.workflowTool(c, grant.AccountID, session.ID, name, args)
		}
	}
	// Record operation names and references only, never arguments, tokens or results.
	if name != "get_controllers" && name != "report_worker" && name != "poll_events" && name != "list_events" {
		entry := controllerEntry{Action: name, Outcome: "ok", Run: strAny(args["loop_id"]), Job: strAny(args["job_id"])}
		if err != nil {
			entry.Outcome = "failed"
			entry.Job = ""
			entry.Run = ""
		} else {
			switch name {
			case "get_job", "update_job", "create_job", "pause_job", "resume_job":
				entry.Job = strAny(args["id"])
			}
			if name == "read_skill" {
				entry.Name = strAny(args["skill"])
				s.flow().RecordUse(session.ID, "skill", entry.Name)
			}
		}
		if len(entry.Job) > 180 {
			entry.Job = ""
		}
		if len(entry.Run) > 100 {
			entry.Run = ""
		}
		if auditErr := s.saveControllerEntry(c, grant, *session, entry); auditErr != nil {
			c.Error(auditErr)
		}
	}
	if err != nil {
		return toolResult(gin.H{"error": scrubPublic(err.Error())}, true)
	}
	return toolResult(payload, false)
}

func (s *Server) toolStarted(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, args map[string]any) gin.H {
	state := s.candidateState(c, grant.AccountID)
	lanes := session.Lanes
	checks := map[string]any{}
	targets := lanes
	if len(targets) == 0 {
		targets = []string{"find", "apply", "outreach"}
	}
	for _, lane := range targets {
		checks[lane] = agentflow.EvaluateLane(viewOf(session), lane)
	}
	lane := ""
	if len(session.Lanes) > 0 {
		lane = session.Lanes[0]
	}
	intake := s.huntIntake(c, grant.AccountID, session.Track, lane)
	out := gin.H{
		"prompts": []string{"get started", "find jobs", "apply jobs", "outreach jobs"},
		"session": session, "lane_checks": checks, "steers": s.flow().Steers(grant.AccountID),
		"loops":       s.flow().Loops(session.ID),
		"candidate":   gin.H{"onboarded": state["onboarded"], "resume_present": state["resume_present"], "missing": state["missing"], "onboarding_url": "/onboarding"},
		"intake":      intake,
		"instruction": "Every agent and subagent must initialize its own session. Call identify with your name and track. On a human message, call route_ask first. If enter_loop, start that loop. If ask_user, ask the question and wait. If specific, use the tool. Lock the run brief in intake before the first search, submit, or send: the profile is the base, memory overrides the same field. Ask what is still open, then start. Report capabilities honestly. Write key facts every tick.",
	}
	if text := strings.TrimSpace(strAny(args["text"])); text != "" {
		out["route"] = agentflow.RouteAsk(text)
	}
	// Firebase migration is an optional account convenience. Keep it out of
	// the normal MCP path unless Firebase is configured and this owner has not
	// linked an identity yet.
	if s.firebaseEnabled() && grant.UserID != "" {
		if linked, linkErr := s.DB.FirebaseLinked(c.Request.Context(), grant.UserID); linkErr == nil && !linked {
			out["migration"] = gin.H{
				"available": true,
				"message":   "Please connect Google to verify your email for dashboard sign-in. Choose “Connect an existing account” and enter your credentials only on the jobOS sign-in page. MCP access continues.",
				"url":       s.publicURL(c) + "/login",
			}
		}
	}
	return out
}

func (s *Server) toolIdentify(session *agentflow.AgentSession, grant agentflow.Grant, args map[string]any) gin.H {
	name := strings.TrimSpace(strAny(args["name"]))
	track := strings.TrimSpace(strAny(args["track"]))
	var meta json.RawMessage
	if raw, ok := args["meta"]; ok {
		meta, _ = json.Marshal(raw)
	}
	if session.Parent != "" {
		return gin.H{"session_id": session.ID, "parent": session.Parent, "name": session.AgentName, "track": session.Track, "shared": true}
	}
	ident := s.flow().Identify(grant.ID, name, track, meta)
	return gin.H{"session_id": session.ID, "parent": session.Parent, "name": ident.Name, "track": session.Track, "shared": s.flow().Shared(grant.ID), "agents": s.flow().Agents(grant.ID)}
}

func (s *Server) toolSetLanes(session *agentflow.AgentSession, args map[string]any) (gin.H, error) {
	raw, _ := args["lanes"].([]any)
	var lanes []string
	for _, item := range raw {
		lane := agentflow.NormalizeLane(strAny(item))
		if lane == "" {
			return nil, errString("lanes are find, apply, and outreach")
		}
		if !containsStr(lanes, lane) {
			lanes = append(lanes, lane)
		}
	}
	if len(lanes) == 0 {
		return nil, errString("pick at least one lane")
	}
	session.Lanes = lanes
	s.flow().UpdateSession(*session)
	return gin.H{"lanes": lanes}, nil
}

func (s *Server) toolCaps(session *agentflow.AgentSession, args map[string]any) gin.H {
	session.Capabilities = agentflow.Capabilities{Browser: truthy(args["browser"]), Email: truthy(args["email"]), WebSearch: truthy(args["web_search"]), Reported: true}
	s.flow().UpdateSession(*session)
	return gin.H{"capabilities": session.Capabilities}
}

func (s *Server) toolStartLoop(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, lane string) (gin.H, error) {
	check := agentflow.EvaluateLane(viewOf(session), lane)
	if check["can"] != true {
		return nil, errString(strAny(check["instruction"]))
	}
	if err := s.requireOnboarded(c, grant.AccountID); err != nil {
		return nil, err
	}
	laneName := strAny(check["lane"])
	if existing, ok := s.flow().RunningLoop(session.ID, laneName); ok {
		return s.loopTick(c, grant, session, existing, false, false)
	}
	loop := s.flow().StartLoop(session.ID, laneName)
	return s.loopTick(c, grant, session, loop, false, false)
}

func (s *Server) toolNextLoop(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, args map[string]any) (gin.H, error) {
	loop, ok := s.flow().LoopByID(strAny(args["loop_id"]))
	if !ok || loop.SessionID != session.ID {
		return nil, errString("loop not found in this session; use list_runs and get_run to recover durable discovery")
	}
	if loop.Status == "ended" {
		return nil, errString("loop already ended; call start_loop")
	}
	if loop.Status == "awaiting_skillify" {
		return nil, errString("this loop is awaiting skillify answers. Call end_loop with answers first.")
	}
	reported := strings.ToLower(strAny(args["status"]))
	note := strAny(args["note"])
	if reported != "running" && reported != "done" && reported != "blocked" {
		return nil, errString("status is running, done, or blocked")
	}
	if reported == "blocked" && strings.TrimSpace(note) == "" {
		return nil, errString("blocked needs a note naming the missing thing")
	}
	if reported != "blocked" {
		check := agentflow.EvaluateLane(viewOf(session), loop.Lane)
		if check["can"] != true {
			return nil, errString(strAny(check["instruction"]))
		}
	}
	loop.Status = reported
	loop.Note = note
	s.flow().SaveLoop(loop)
	nothingNew := false
	if report, ok := args["memory_report"].(map[string]any); ok {
		nothingNew = truthy(report["nothing_new"])
	}
	return s.loopTick(c, grant, session, loop, true, nothingNew)
}

func (s *Server) toolReadSkill(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, name string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	skills, _, err := s.DB.ListSkillsFiltered(c.Request.Context(), viewerSkillFilter(p, grant.AccountID))
	if err != nil {
		return nil, err
	}
	var best store.Skill
	found := false
	for _, skill := range skills {
		if skill.Slug == name || skill.Name == name || skill.ID == name {
			if !found || preferSkill(skill, best) {
				best = skill
				found = true
			}
		}
	}
	if found {
		s.noteSkillLoad(c, grant, best, session.Label)
		intake, body := s.withIntake(c, grant, best.Role, sessionLane(session), best.Body)
		return gin.H{"id": best.ID, "slug": best.Slug, "name": best.Name, "body": body, "intake": intake, "role": best.Role}, nil
	}
	recs, err := s.DB.ListRecordings(c.Request.Context(), grant.AccountID, "")
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		if (rec.ID == name || rec.SkillID == name) && canSeeRecording(p, rec) {
			intake, body := s.withIntake(c, grant, "", sessionLane(session), rec.Body)
			return gin.H{"id": rec.ID, "origin": rec.Origin, "status": rec.Status, "body": body, "intake": intake, "pending": rec.Status == "pending"}, nil
		}
	}
	return nil, errString("skill not found")
}

func (s *Server) toolRecordUse(_ *gin.Context, _ agentflow.Grant, session agentflow.AgentSession, kind, name string) (gin.H, error) {
	// In-memory session audit only. Durable skill load counts come from
	// get_skill / read_skill (noteSkillLoad). Agents that follow the usual
	// read_skill then record_use path must not double-increment use_count.
	use := s.flow().RecordUse(session.ID, kind, name)
	return gin.H{"id": use.ID, "kind": use.Kind, "name": use.Name, "session_id": use.SessionID, "created_at": use.CreatedAt}, nil
}

func (s *Server) toolRecall(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	items, err := s.DB.ListMemory(c.Request.Context(), grant.AccountID, strAny(args["pod"]))
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strAny(args["q"]))
	var kept []store.MemoryItem
	for _, item := range items {
		if q == "" || strings.Contains(strings.ToLower(item.Title+" "+item.Body), q) {
			kept = append(kept, item)
		}
	}
	if kept == nil {
		kept = []store.MemoryItem{}
	}
	return gin.H{"items": kept}, nil
}

func (s *Server) toolWriteMemory(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(strAny(args["kind"])))
	title := strings.Join(strings.Fields(strAny(args["title"])), " ")
	body := strings.TrimSpace(strAny(args["body"]))
	if kind == "" || body == "" {
		return nil, errString("kind and body are required")
	}
	podRaw := strAny(args["pod"])
	if strings.TrimSpace(podRaw) == "" && session.Track != "" {
		podRaw = "track:" + session.Track
	}
	pod, msg := resolveWritePod(p, podRaw)
	if msg != "" {
		return nil, errString(msg)
	}
	if errText := validateMemory(pod, kind, title, body); errText != "" {
		return nil, errString(errText)
	}
	importance := intAny(args["importance"], 2)
	if importance < 1 || importance > 3 {
		return nil, errString("importance must be 1, 2, or 3")
	}
	existing, _ := s.DB.ListMemory(c.Request.Context(), grant.AccountID, pod)
	digest := hash(strings.ToLower(kind + "\n" + title + "\n" + body + "\n" + strAny(args["company"]) + "\n" + strAny(args["job_id"])))
	for _, item := range existing {
		if item.ContentHash == digest {
			return gin.H{"item": item, "status": "exists"}, nil
		}
	}
	if memoryOverCap(existing, pod, importance) {
		return nil, errString("memory write cap reached for this pod")
	}
	var tags []string
	if raw, ok := args["tags"].([]any); ok {
		for _, item := range raw {
			if t := strings.TrimSpace(strAny(item)); t != "" {
				tags = append(tags, t)
			}
		}
	}
	item := store.MemoryItem{
		ID: newID("mem_"), AccountID: grant.AccountID, Pod: pod, Kind: kind, Title: title, Body: body,
		JobID: strAny(args["job_id"]), Company: strAny(args["company"]), PersonID: strAny(args["person_id"]),
		ContentHash: digest, Importance: strconv.Itoa(importance),
		ExpiresAt: defaultExpiry(pod, kind, strconv.Itoa(importance)), Tags: mustJSON(tags),
		SolidifyStatus: "none", CreatedBy: p.UserID, CreatedAt: now(), UpdatedAt: now(),
	}
	if err := s.DB.SaveMemory(c.Request.Context(), item); err != nil {
		return nil, err
	}
	s.noteLoopMemory(session.ID, item.ID)
	s.invalidateRecall(c, grant.AccountID)
	return gin.H{"item": item, "status": "stored"}, nil
}

func (s *Server) toolListJobs(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	limit := intAny(args["limit"], pageSizeDefault)
	if limit < 1 {
		limit = pageSizeDefault
	}
	if limit > pageSizeMax {
		limit = pageSizeMax
	}
	offset := intAny(args["offset"], 0)
	if offset < 0 {
		offset = 0
	}
	board := strings.TrimSpace(strAny(args["board"]))
	if id := strAny(args["board_id"]); id != "" {
		board = id
	}
	if _, specified := args["board"]; specified && board == "" {
		return nil, errString("board name is required")
	}
	var stopped *bool
	if v, ok := args["stopped"].(bool); ok {
		stopped = &v
	}
	jobs, matched, _, err := s.DB.ListJobs(c.Request.Context(), store.JobFilter{
		AccountID: grant.AccountID, Board: board, Q: strAny(args["q"]), Stopped: stopped, Status: strAny(args["status"]), ApplyURL: strAny(args["apply_url"]),
		Sort: strAny(args["sort"]), Dir: strAny(args["dir"]), Tag: strAny(args["tag"]), SortTag: strAny(args["sort_tag"]),
		View: "card", Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	if jobs == nil {
		jobs = []store.Job{}
	}
	jobs = jobCards(jobs)
	next := 0
	if offset+len(jobs) < matched {
		next = offset + len(jobs)
	}
	result := gin.H{"jobs": jobs, "matched": matched, "count": len(jobs), "limit": limit, "offset": offset, "next_offset": next}
	if lane := strAny(args["lane"]); lane != "" {
		role := map[string]string{"find": "discovery", "apply": "apply", "outreach": "outreach"}[lane]
		next := map[string][]string{}
		for _, job := range jobs {
			if !job.Stopped {
				next[job.Status] = nextStatuses(job.Status, role)
			}
		}
		result["next_statuses"] = next
	}
	if board != "" {
		result["board"] = board
	}
	return result, nil
}

func (s *Server) toolGetJob(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	job, err := s.DB.Job(c.Request.Context(), grant.AccountID, id)
	if err != nil {
		return nil, errString("job not found")
	}
	return gin.H{"job": job}, nil
}

func (s *Server) toolCreateJob(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, args map[string]any) (gin.H, error) {
	if err := gateCreateJob(session); err != nil {
		return nil, err
	}
	if err := s.requireOnboarded(c, grant.AccountID); err != nil {
		return nil, err
	}
	company := strings.TrimSpace(strAny(args["company"]))
	title := strings.TrimSpace(strAny(args["title"]))
	if company == "" || title == "" {
		return nil, errString("company and title are required")
	}
	location := strAny(args["location"])
	// FindDuplicate runs before applyJobToolPatch copies apply_packet.url onto ApplyURL.
	// A normalize_hit create_job object nests the employer URL there, so read it now.
	matchURL := strAny(args["apply_url"])
	if matchURL == "" {
		matchURL = strAny(args["url"])
	}
	if matchURL == "" {
		matchURL = packetArgString(args["apply_packet"], "url")
	}
	if dup, ok, err := s.DB.FindDuplicate(c.Request.Context(), grant.AccountID, matchURL, company, title, location, strAny(args["req_id"])); err != nil {
		return nil, err
	} else if ok {
		return gin.H{"job": dup, "status": "exists"}, nil
	}
	id := strAny(args["id"])
	if id == "" {
		id = slug(company, title)
		if req := strAny(args["req_id"]); req != "" {
			id += "-" + digestOf(req)[:12]
		}
	}
	if _, err := s.DB.Job(c.Request.Context(), grant.AccountID, id); err == nil {
		return nil, errString("job id already exists; supply a distinct id")
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	j := store.Job{
		AccountID: grant.AccountID, ID: id, Company: company, Title: title, Status: "discovered",
		URL: strAny(args["url"]), ApplyURL: strAny(args["apply_url"]), Location: strAny(args["location"]),
		CreatedAt: now(), UpdatedAt: now(), CreatedByRole: "discovery",
		Sources: json.RawMessage("[]"), Research: json.RawMessage("{}"), ApplyPacket: json.RawMessage("{}"),
	}
	applyJobToolPatch(&j, args)
	if err := applyExpiry(&j, args, "", "discovery"); err != nil {
		return nil, err
	}
	if err := s.DB.SaveJob(c.Request.Context(), j); err != nil {
		return nil, err
	}
	s.publishToolJob(c, j, "create", "discovery", "", session.AgentName, grant.ID)
	return gin.H{"job": j}, nil
}

func (s *Server) publishToolJob(c *gin.Context, j store.Job, action, role, from, actor, controller string) {
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: j.AccountID, JobID: j.ID, TS: now(), ActorRole: role, Actor: actor, FromStatus: from, ToStatus: j.Status, Action: action, Fields: mustJSON(gin.H{"status": j.Status, "controller_id": controller})})
	s.invalidateJobs(c, j.AccountID)
	s.RT.Publish(j.AccountID, "job", gin.H{"action": action, "id": j.ID})
}

func (s *Server) toolUpdateJob(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, args map[string]any) (gin.H, error) {
	lane := agentflow.NormalizeLane(strAny(args["lane"]))
	if lane == "" {
		lane = "apply"
	}
	if err := gateLane(session, lane); err != nil {
		return nil, err
	}
	job, err := s.DB.Job(c.Request.Context(), grant.AccountID, strAny(args["id"]))
	if err != nil {
		return nil, errString("job not found")
	}
	if job.Stopped {
		return nil, errString("job is paused")
	}
	role := map[string]string{"find": "discovery", "apply": "apply", "outreach": "outreach"}[lane]
	if job.PendingListing() && job.Unavailable(now()) {
		job.Status = "expired"
	}
	from := job.Status
	next := nextStatuses(job.Status, role)
	if status := strAny(args["status"]); status != "" {
		if !transitionOK(job.Status, status) || (!laneFor(role)[status] && status != "rejected") {
			return nil, errString("invalid transition from " + job.Status + " for " + lane + "; next statuses: " + strings.Join(next, ", "))
		}
		if status == "rejected" {
			by := strAny(args["rejection_by"])
			if by != "company" && by != "user" {
				return nil, errString("set rejection_by to company or user")
			}
			rejection := gin.H{"by": by}
			for _, key := range []string{"company_remarks", "user_remarks"} {
				if v, ok := args[key].(string); ok {
					rejection[key] = v
				}
			}
			job.Rejection = mustJSON(rejection)
		}
		job.Status = status
	}
	applyJobToolPatch(&job, args)
	if err := applyExpiry(&job, args, from, role); err != nil {
		return nil, err
	}
	if args["dry_run"] == true {
		return gin.H{"dry_run": true, "preview": job, "next_statuses": next}, nil
	}
	job.UpdatedAt = jobVersion()
	if err := s.DB.SaveJob(c.Request.Context(), job); err != nil {
		return nil, err
	}
	s.publishToolJob(c, job, "patch", role, from, session.AgentName, grant.ID)
	saved, err := s.DB.Job(c.Request.Context(), grant.AccountID, job.ID)
	if err != nil || saved.Status != job.Status {
		return nil, errString("write completed but status verification failed; read get_job before retrying")
	}
	return gin.H{"job": saved, "verified_status": saved.Status, "next_statuses": nextStatuses(saved.Status, role)}, nil
}

func (s *Server) toolPeople(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil || !canReadPeople(p) {
		return nil, errString("only outreach or admin can read people")
	}
	people, err := s.DB.ListPeople(c.Request.Context(), p.AccountID, strAny(args["company"]), strAny(args["job_id"]))
	if err != nil {
		return nil, err
	}
	if people == nil {
		people = []store.Person{}
	}
	return gin.H{"people": people}, nil
}

func (s *Server) openJobs(c *gin.Context, accountID string) ([]agentflow.JobView, error) {
	stopped := false
	jobs, _, _, err := s.DB.ListJobs(c.Request.Context(), store.JobFilter{AccountID: accountID, Stopped: &stopped, Limit: 200})
	if err != nil {
		return nil, err
	}
	out := make([]agentflow.JobView, 0, len(jobs))
	for _, job := range jobs {
		if job.Unavailable(now()) && job.Status != "expired" {
			continue
		}
		var sources []string
		_ = json.Unmarshal(job.Sources, &sources)
		out = append(out, agentflow.JobView{ExpiresAt: job.ExpiresAt, Freshness: job.Freshness, ID: job.ID, Status: job.Status, Stopped: job.Stopped, Sources: sources, Company: job.Company, Title: job.Title, ApplyKind: job.ApplyKind})
	}
	return out, nil
}

func (s *Server) requireOnboarded(c *gin.Context, accountID string) error {
	state := s.candidateState(c, accountID)
	if state["onboarded"] != true {
		return errString("The candidate profile is not onboarded. Tell the human to finish /onboarding. Do not invent one.")
	}
	return nil
}

func gateCreateJob(session agentflow.AgentSession) error {
	if !containsStr(session.Lanes, "find") {
		return errString("create_job is on the find lane. Call set_session_lanes first.")
	}
	if !session.Capabilities.Reported {
		return errString("report_capabilities before create_job")
	}
	if !session.Capabilities.Browser && !session.Capabilities.WebSearch {
		return errString("Logging a job needs a browser or web_search. Report one with report_capabilities.")
	}
	return nil
}

func gateLane(session agentflow.AgentSession, lane string) error {
	check := agentflow.EvaluateLane(viewOf(session), lane)
	if check["can"] != true {
		return errString(strAny(check["instruction"]))
	}
	return nil
}

func viewOf(session agentflow.AgentSession) agentflow.SessionView {
	return agentflow.SessionView{Lanes: session.Lanes, Capabilities: session.Capabilities}
}

func toolResult(payload any, isError bool) gin.H {
	raw, _ := json.MarshalIndent(payload, "", "  ")
	return gin.H{"content": []gin.H{{"type": "text", "text": string(raw)}}, "isError": isError}
}

func jobWriteProps(extra gin.H) gin.H {
	props := gin.H{
		"url": gin.H{"type": "string"}, "apply_url": gin.H{"type": "string"}, "location": gin.H{"type": "string"},
		"verified_open": gin.H{"type": "boolean", "description": "After live verification of an expired role with no new deadline, set true with notes and status discovered on find lane."}, "expires_at": gin.H{"type": "string", "description": "Verified employer deadline in RFC3339. Omit for automatic estimate."}, "posted_at": gin.H{"type": "string"}, "pay": gin.H{"type": "string"}, "ats": gin.H{"type": "string"},
		"req_id": gin.H{"type": "string"}, "remote": gin.H{"type": "string"}, "apply_kind": gin.H{"type": "string"},
		"description": gin.H{"type": "string"}, "expectations": gin.H{"type": "string"}, "notes": gin.H{"type": "string"},
		"sources":      gin.H{"type": "array"},
		"research":     gin.H{"type": "object"},
		"apply_packet": gin.H{"type": "object"},
	}
	for key, value := range extra {
		props[key] = value
	}
	return props
}

// A smaller discovery surface for board clients. Authorization still happens on every call.
func advertisedTools(profile string) []gin.H {
	tools := toolCatalog()
	if profile != "board" {
		return tools
	}
	out := []gin.H{}
	for _, tool := range tools {
		if _, ok := workflowFields[strAny(tool["name"])]; ok {
			out = append(out, tool)
			continue
		}
		switch tool["name"] {
		case "get_started", "identify", "route_ask", "report_capabilities", "set_session_lanes", "evaluate_lane",
			"read_skill", "manage_board", "list_job_tags", "define_job_tag", "set_job_tags", "get_controllers", "report_worker", "get_focus", "record_activity", "list_jobs", "get_job", "normalize_hit", "create_job", "update_job",
			"resume_connect", "resume_source", "resume_variant", "get_resume", "put_resume", "list_people", "get_person", "create_person", "update_person", "pause_job", "resume_job", "get_expiry_digest", "list_agents", "list_events":
			out = append(out, tool)
		}
	}
	return out
}

func personProps(update bool) gin.H {
	props := gin.H{}
	for _, key := range []string{"name", "title", "company", "email", "notes", "linkedin", "linkedin_url", "job_id"} {
		props[key] = gin.H{"type": "string"}
	}
	props["other_job_ids"] = gin.H{"type": "array", "items": gin.H{"type": "string"}, "description": "Additional job links. Supplying this replaces the additional list."}
	props["do_not_contact"] = gin.H{"type": "boolean"}
	if update {
		for _, key := range []string{"id", "link_job_id", "unlink_job_id"} {
			props[key] = gin.H{"type": "string"}
		}
	}
	return props
}

func toolCatalog() []gin.H {
	lane := gin.H{"type": "string", "enum": []string{"find", "apply", "outreach"}}
	obj := func(props gin.H, required ...string) gin.H {
		body := gin.H{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			body["required"] = required
		}
		return body
	}
	return append(workflowCatalog(), []gin.H{
		{"name": "get_controllers", "description": "Read controllers, temporary workers, loops, usage and recent audit. Non-admins see their own controller.", "inputSchema": obj(gin.H{})},
		{"name": "report_worker", "description": "Start a temporary worker with name, short task, status running and optional loop_id and job_id. Use returned worker_id to report progress within 30 minutes or finish. Never include secrets.", "inputSchema": obj(gin.H{"worker_id": gin.H{"type": "string"}, "name": gin.H{"type": "string"}, "task": gin.H{"type": "string"}, "job_id": gin.H{"type": "string"}, "loop_id": gin.H{"type": "string"}, "status": gin.H{"type": "string", "enum": []string{"running", "blocked", "completed", "failed", "cancelled"}}}, "status")},
		{"name": "get_started", "description": "Call after identify. Pass the human message as text when you have one.", "inputSchema": obj(gin.H{"text": gin.H{"type": "string"}})},
		{"name": "route_ask", "description": "Classify the human's message. Vague find/apply/outreach asks enter that loop without asking. Specific tool commands do not.", "inputSchema": obj(gin.H{"text": gin.H{"type": "string"}}, "text")},
		{"name": "identify", "description": "Required before work. Claim a stable name per session. Subagents initialize separately and set parent to their lead name. Call again when the track changes.", "inputSchema": obj(gin.H{"parent": gin.H{"type": "string"}, "name": gin.H{"type": "string"}, "track": gin.H{"type": "string"}, "meta": gin.H{"type": "object"}}, "name")},
		{"name": "ask_session_lanes", "description": "Use only when route_ask says ask_user.", "inputSchema": obj(gin.H{})},
		{"name": "set_session_lanes", "description": "Switch find, apply, and/or outreach on this connection.", "inputSchema": obj(gin.H{"lanes": gin.H{"type": "array", "items": lane}}, "lanes")},
		{"name": "report_capabilities", "description": "Report browser, web_search, and email for this client.", "inputSchema": obj(gin.H{"browser": gin.H{"type": "boolean"}, "web_search": gin.H{"type": "boolean"}, "email": gin.H{"type": "boolean"}}, "browser", "email")},
		{"name": "evaluate_lane", "description": "Check whether this session can run a lane.", "inputSchema": obj(gin.H{"lane": lane}, "lane")},
		{"name": "start_loop", "description": "Start a track run and return the recipe for that lane. The agent executes the recipe.", "inputSchema": obj(gin.H{"lane": lane}, "lane")},
		{"name": "next_loop", "description": "Report progress on a recipe. status is required: running, done, or blocked. A blocked report needs note. Write a key fact or pass memory_report.nothing_new first.", "inputSchema": obj(gin.H{"loop_id": gin.H{"type": "string"}, "status": gin.H{"type": "string", "enum": []string{"running", "done", "blocked"}}, "note": gin.H{"type": "string"}, "memory_report": gin.H{"type": "object", "properties": gin.H{"nothing_new": gin.H{"type": "boolean"}, "reason": gin.H{"type": "string"}}}}, "loop_id", "status")},
		{"name": "end_loop", "description": "Finish a loop. Asks the human to skillify only a new portal or apply flow.", "inputSchema": obj(gin.H{"loop_id": gin.H{"type": "string"}, "answers": gin.H{"type": "array", "items": gin.H{"type": "object"}}}, "loop_id")},
		{"name": "read_skill", "description": "Read a skill body.", "inputSchema": obj(gin.H{"skill": gin.H{"type": "string"}}, "skill")},
		{"name": "record_use", "description": "Record a tool or source you used.", "inputSchema": obj(gin.H{"kind": gin.H{"type": "string"}, "name": gin.H{"type": "string"}}, "kind", "name")},
		{"name": "read_steers", "description": "Read human steers.", "inputSchema": obj(gin.H{})},
		{"name": "whoami", "description": "Return the Hub principal for this MCP grant.", "inputSchema": obj(gin.H{})},
		{"name": "onboarding", "description": "Return onboarding pack hints for this track.", "inputSchema": obj(gin.H{})},
		{"name": "candidate_status", "description": "Candidate onboard status (public fields).", "inputSchema": obj(gin.H{})},
		{"name": "get_candidate", "description": "Read candidate YAML if present.", "inputSchema": obj(gin.H{})},
		{"name": "recall_memory", "description": "Recall memory for this account.", "inputSchema": obj(gin.H{"q": gin.H{"type": "string"}, "pod": gin.H{"type": "string"}})},
		{"name": "list_memory", "description": "List/recall memory items (alias of recall_memory).", "inputSchema": obj(gin.H{"q": gin.H{"type": "string"}, "pod": gin.H{"type": "string"}})},
		{"name": "write_memory", "description": "Write a key fact immediately. Importance 2–3 skips the write cap. title is 8–120 characters. pod defaults to this session's track.", "inputSchema": obj(gin.H{"kind": gin.H{"type": "string", "enum": []string{"working_note", "reminder", "fact", "portal_quirk", "blocker", "tool_failure", "company_note", "process_note", "person_hint", "search_coverage", "catalog_note", "candidate_constraint", "hub_note"}}, "body": gin.H{"type": "string"}, "pod": gin.H{"type": "string"}, "title": gin.H{"type": "string", "minLength": 8, "maxLength": 120}, "job_id": gin.H{"type": "string"}, "company": gin.H{"type": "string"}, "person_id": gin.H{"type": "string"}, "importance": gin.H{"type": "integer"}, "tags": gin.H{"type": "array", "items": gin.H{"type": "string"}}}, "kind", "body", "title")},
		{"name": "delete_memory", "description": "Delete a memory item.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "solidify_memory", "description": "Mark a memory item for solidify/playbook promotion.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "manage_board", "description": "Create a named board with action=save. Filters combine with AND. Omit filters for pins only. Use replace=true to replace all existing rules. Pin or unpin one job with job_id without changing other tags. member reports whether automatic rules or pins still include the job.", "inputSchema": obj(gin.H{
			"name": gin.H{"type": "string"}, "action": gin.H{"type": "string", "enum": []string{"save", "pin", "unpin"}},
			"job_id": gin.H{"type": "string"}, "q": gin.H{"type": "string"}, "tag": gin.H{"type": "string"}, "status": gin.H{"type": "string", "enum": statuses}, "stopped": gin.H{"type": "boolean"}, "replace": gin.H{"type": "boolean"},
		}, "name", "action")},
		{"name": "list_job_tags", "description": "List account tag definitions. Set boards_only=true for saved board names and rules.", "inputSchema": obj(gin.H{"boards_only": gin.H{"type": "boolean"}})},
		{"name": "define_job_tag", "description": "Define an account tag and its fixed value type (find lane).", "inputSchema": obj(gin.H{"name": gin.H{"type": "string"}, "value_type": gin.H{"type": "string", "enum": []string{"int", "string", "boolean"}}}, "name", "value_type")},
		{"name": "set_job_tags", "description": "Replace a job's tags. Values may be null or match the definition type.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "lane": lane, "tags": gin.H{"type": "array", "items": gin.H{"type": "object", "properties": gin.H{"name": gin.H{"type": "string"}, "value_type": gin.H{"type": "string", "enum": []string{"int", "string", "boolean"}}, "value": gin.H{}}, "required": []string{"name", "value_type"}}}}, "id", "lane", "tags")},
		{"name": "get_focus", "description": "Read Focus metrics inputs and prioritized actions. Supply job_id for one job timeline and evidence.", "inputSchema": obj(gin.H{"job_id": gin.H{"type": "string"}})},
		{"name": "record_activity", "description": "Append job activity. Use original HTTPS url and provider record_id. Never claim verification. Timing is admin-only. Read get_focus to verify.", "inputSchema": obj(gin.H{"kind": gin.H{"type": "string", "enum": focusKinds}, "job_id": gin.H{"type": "string"}, "note": gin.H{"type": "string"}, "url": gin.H{"type": "string"}, "record_id": gin.H{"type": "string"}, "at": gin.H{"type": "string", "description": "RFC3339 occurrence or scheduled deadline/interview time"}, "first": gin.H{"type": "integer", "minimum": 10}, "next": gin.H{"type": "integer", "minimum": 1}}, "kind")},
		{"name": "get_expiry_digest", "description": "List pending jobs due in the next three hours and recently expired listings awaiting verification from the previous three hours. Browser alerts require user opt-in on the board.", "inputSchema": obj(gin.H{})},
		{"name": "list_jobs", "description": "List jobs. Pass lane to see next_statuses by current status. Use board for automatic matches plus manual tags (see list_job_tags). Use sort=expires_at and dir=asc to prioritize closing listings. Cards include freshness, expires_at and expiry_source. sort=posted_at and dir=desc puts a real employer publish time first and an empty posted_at last. The card includes posted_at, ats, pay, score, and apply_kind.", "inputSchema": obj(gin.H{"lane": lane, "status": gin.H{"type": "string", "enum": append([]string(nil), statuses...)}, "board_id": gin.H{"type": "string"}, "board": gin.H{"type": "string", "description": "Exact saved name from list_job_tags. Extra filters narrow both automatic and pinned jobs."}, "q": gin.H{"type": "string", "description": "Literal text in company, title, location or notes"}, "stopped": gin.H{"type": "boolean"}, "apply_url": gin.H{"type": "string"}, "tag": gin.H{"type": "string", "description": "Filter by tag presence"}, "sort_tag": gin.H{"type": "string", "description": "Sort by this tag value, with missing values last"}, "sort": gin.H{"type": "string", "enum": []string{"expires_at", "posted_at", "updated", "company", "title", "status"}}, "dir": gin.H{"type": "string", "enum": []string{"asc", "desc"}}, "limit": gin.H{"type": "integer"}, "offset": gin.H{"type": "integer"}})},
		{"name": "get_job", "description": "Read one job.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "normalize_hit", "description": "Normalize one public job object into the shared hit. Pass the starter's source string and the raw object. Does not guess a publish time. Pass the returned create_job object to create_job with company and title.", "inputSchema": obj(gin.H{"source": gin.H{"type": "string"}, "raw": gin.H{"type": "object"}}, "source", "raw")},
		{"name": "create_job", "description": "Create a discovered job. Find lane only. Write posted_at only when research.date_quality is employer_publish. Pass research and apply_packet on this call.", "inputSchema": obj(jobWriteProps(gin.H{"company": gin.H{"type": "string"}, "title": gin.H{"type": "string"}, "id": gin.H{"type": "string"}}), "company", "title")},
		{"name": "update_job", "description": "Preview with dry_run=true before changing status. Checks lane, pause and transition. Writes return verified_status. Rejection requires rejection_by.", "inputSchema": obj(jobWriteProps(gin.H{"dry_run": gin.H{"type": "boolean"}, "company_remarks": gin.H{"type": "string"}, "user_remarks": gin.H{"type": "string"}, "rejection_by": gin.H{"type": "string", "enum": []string{"company", "user"}}, "id": gin.H{"type": "string"}, "lane": lane, "status": gin.H{"type": "string", "enum": append([]string(nil), statuses...)}, "proof": gin.H{"type": "object"}, "outreach_packet": gin.H{"type": "object"}}), "id")},
		{"name": "delete_job", "description": "Delete a job (admin).", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "stop_job", "description": "Stop a job with a reason.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "reason": gin.H{"type": "string"}}, "id")},
		{"name": "pause_job", "description": "Pause (stop) a job.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "resume_job", "description": "Resume a stopped job.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "get_action_approval_link", "description": "For separately requested Apply or Outreach only. Get a read-only human approval link. Does not grant permission or enqueue work.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "action": gin.H{"type": "string", "enum": []string{"send", "submit"}}}, "id", "action")},
		{"name": "take_action_permit", "description": "Consume a claimed, human-approved submit or send once, immediately before execution. Never retry the external action on uncertainty.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "action": gin.H{"type": "string", "enum": []string{"send", "submit"}}}, "id", "action")},
		{"name": "queue_push", "description": "Push a queue item.", "inputSchema": obj(gin.H{"kind": gin.H{"type": "string"}, "job_id": gin.H{"type": "string"}}, "kind")},
		{"name": "queue_claim", "description": "Claim queue work for this track.", "inputSchema": obj(gin.H{"kinds": gin.H{"type": "array", "items": gin.H{"type": "string"}}, "limit": gin.H{"type": "integer"}})},
		{"name": "queue_ack", "description": "Ack a claimed queue item.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "queue_nack", "description": "Nack a claimed queue item.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "queue_mine", "description": "List queue items claimed by this agent.", "inputSchema": obj(gin.H{})},
		{"name": "queue_list", "description": "List open queue items.", "inputSchema": obj(gin.H{})},
		{"name": "list_people", "description": "Find outreach contacts by company or any linked job_id. Respect do_not_contact.", "inputSchema": obj(gin.H{"company": gin.H{"type": "string"}, "job_id": gin.H{"type": "string"}})},
		{"name": "create_person", "description": "Create a shared outreach contact with a primary job_id, optional other_job_ids, profile, email, notes and contact preference.", "inputSchema": obj(personProps(false), "name")},
		{"name": "get_person", "description": "Read one person.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "update_person", "description": "Edit a shared contact. Use link_job_id or unlink_job_id to change one relationship. Use empty strings to clear fields. Omitted fields stay unchanged.", "inputSchema": obj(personProps(true), "id")},
		{"name": "list_skills", "description": "List registry skills.", "inputSchema": obj(gin.H{"tag": gin.H{"type": "string"}, "scope": gin.H{"type": "string"}, "status": gin.H{"type": "string"}})},
		{"name": "get_skill", "description": "Get one registry skill.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "list_mcps", "description": "List registry MCPs.", "inputSchema": obj(gin.H{})},
		{"name": "get_mcp", "description": "Get one registry MCP.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "list_events", "description": "List job events and MCP audit entries (mcp.*), newest first.", "inputSchema": obj(gin.H{"job_id": gin.H{"type": "string"}, "limit": gin.H{"type": "integer"}})},
		{"name": "heartbeat", "description": "Presence heartbeat for this agent.", "inputSchema": obj(gin.H{"status": gin.H{"type": "string"}, "note": gin.H{"type": "string"}})},
		{"name": "meta", "description": "Hub meta (statuses, tracks, capabilities).", "inputSchema": obj(gin.H{})},
		{"name": "list_agents", "description": "List track owners and agents. Admins also see per-session MCP activity and recent audit entries.", "inputSchema": obj(gin.H{})},
		{"name": "create_agent", "description": "Mint an agent API key (owner/admin).", "inputSchema": obj(gin.H{"display_name": gin.H{"type": "string"}, "track": gin.H{"type": "string"}}, "display_name")},
		{"name": "rotate_agent_key", "description": "Rotate an agent/owner API key.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "disable_agent", "description": "Disable an agent or owner.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "put_candidate", "description": "Write candidate YAML (admin).", "inputSchema": obj(gin.H{"yaml": gin.H{"type": "string"}}, "yaml")},
		resumeCatalog("resume_connect", "Manage optional Resume-AI OAuth. Start and disconnect require human confirmation.", []string{"status", "start", "disconnect"}, nil),
		resumeCatalog("resume_source", "List private drafts or import a new draft after PDF consent. Use draft_save fields without id or revision.", []string{"status", "list", "select", "mode", "consent", "stage", "import", "dismiss"}, gin.H{"id": gin.H{"type": "string"}, "revision": gin.H{"type": "integer"}, "digest": gin.H{"type": "string"}, "mode": gin.H{"type": "string"}, "job_id": gin.H{"type": "string"}, "rows": gin.H{"type": "array", "items": gin.H{"type": "object"}}, "draft": gin.H{"type": "object"}}),
		resumeCatalog("resume_variant", "Prepare a private job fork, inspect blocks, propose edits for owner review, or request PDF approval. Never publishes or submits.", []string{"status", "prepare", "blocks", "propose", "compare", "review", "approve", "original"}, gin.H{"job_id": gin.H{"type": "string"}, "reference": gin.H{"type": "string"}, "instruction": gin.H{"type": "string"}, "edits": gin.H{"type": "array", "items": gin.H{"type": "object"}}}),
		{"name": "get_resume", "description": "Use job_id for an approved job PDF. Get resume metadata and authenticated Pro-sume launch page when configured. Includes base64 PDF unless metadata_only.", "inputSchema": obj(gin.H{"metadata_only": gin.H{"type": "boolean"}, "job_id": gin.H{"type": "string"}})},
		{"name": "put_resume", "description": "Upload resume PDF as base64 (admin).", "inputSchema": obj(gin.H{"base64": gin.H{"type": "string"}}, "base64")},
		{"name": "memory_pods", "description": "List writable memory pods and policy.", "inputSchema": obj(gin.H{})},
		{"name": "patch_memory", "description": "Patch a memory item.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "title": gin.H{"type": "string"}, "body": gin.H{"type": "string"}, "kind": gin.H{"type": "string"}}, "id")},
		{"name": "move_memory", "description": "Move or copy a memory item to another pod.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "pod": gin.H{"type": "string"}, "kind": gin.H{"type": "string"}, "keep_original": gin.H{"type": "boolean"}}, "id", "pod")},
		{"name": "list_presence", "description": "List presence heartbeats.", "inputSchema": obj(gin.H{})},
		{"name": "get_presence", "description": "Get one user's presence.", "inputSchema": obj(gin.H{"user_id": gin.H{"type": "string"}}, "user_id")},
		{"name": "create_message", "description": "Send an in-hub message.", "inputSchema": obj(gin.H{"body": gin.H{"type": "string"}, "to_user_id": gin.H{"type": "string"}, "to_track": gin.H{"type": "string"}, "job_id": gin.H{"type": "string"}, "type": gin.H{"type": "string"}}, "body")},
		{"name": "list_messages", "description": "List visible messages.", "inputSchema": obj(gin.H{"unread": gin.H{"type": "boolean"}})},
		{"name": "read_message", "description": "Mark a message read.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "create_skill", "description": "Create a local draft skill.", "inputSchema": obj(gin.H{"name": gin.H{"type": "string"}, "body": gin.H{"type": "string"}, "kind": gin.H{"type": "string"}}, "name", "body")},
		{"name": "patch_skill", "description": "Patch a registry skill.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "name": gin.H{"type": "string"}, "body": gin.H{"type": "string"}, "status": gin.H{"type": "string"}}, "id")},
		{"name": "fork_skill", "description": "Fork a skill to a local draft.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "create_recording", "description": "Enqueue a skill.record recording.", "inputSchema": obj(gin.H{"body": gin.H{"type": "string"}, "skill_id": gin.H{"type": "string"}, "origin": gin.H{"type": "string"}})},
		{"name": "list_recordings", "description": "List skill recordings.", "inputSchema": obj(gin.H{"status": gin.H{"type": "string"}})},
		{"name": "get_recording", "description": "Get one recording.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}}, "id")},
		{"name": "proctor_recording", "description": "Proctor a recording (maintainer).", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "status": gin.H{"type": "string"}, "note": gin.H{"type": "string"}}, "id")},
		{"name": "promote_recording", "description": "Promote a recording (maintainer).", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "note": gin.H{"type": "string"}}, "id")},
		{"name": "decline_recording", "description": "Decline a recording (maintainer).", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "note": gin.H{"type": "string"}}, "id")},
		{"name": "hygiene", "description": "Job status hygiene counts (admin/maintainer).", "inputSchema": obj(gin.H{})},
		{"name": "vacuum", "description": "Hygiene vacuum note (admin/maintainer).", "inputSchema": obj(gin.H{})},
		{"name": "import_jobs", "description": "Import historical jobs (admin/maintainer).", "inputSchema": obj(gin.H{"jobs": gin.H{"type": "array"}}, "jobs")},
		{"name": "export_ledger", "description": "Export jobs+events ledger snapshot (admin/maintainer).", "inputSchema": obj(gin.H{})},
		{"name": "skills_zip", "description": "Download the skills pack zip as base64.", "inputSchema": obj(gin.H{})},
		{"name": "rebuild_pack", "description": "Rebuild/seed the skills pack (maintainer).", "inputSchema": obj(gin.H{})},
		{"name": "dashboard", "description": "Job status counts and onboard/cache/blob summary.", "inputSchema": obj(gin.H{})},
		{"name": "list_users", "description": "List account users (optional kind/track filters).", "inputSchema": obj(gin.H{"kind": gin.H{"type": "string"}, "track": gin.H{"type": "string"}})},
		{"name": "seed_registry", "description": "Seed shared skills/MCPs into the registry (maintainer).", "inputSchema": obj(gin.H{})},
		{"name": "add_token_burn", "description": "Record a token burn metric.", "inputSchema": obj(gin.H{"tool_name": gin.H{"type": "string"}, "prompt_tokens": gin.H{"type": "integer"}, "completion_tokens": gin.H{"type": "integer"}, "total_tokens": gin.H{"type": "integer"}, "cost_usd": gin.H{"type": "number"}, "skill": gin.H{"type": "string"}, "lane": gin.H{"type": "string"}, "job_id": gin.H{"type": "string"}}, "tool_name")},
		{"name": "list_token_burns", "description": "List token burns (admin/maintainer).", "inputSchema": obj(gin.H{"limit": gin.H{"type": "integer"}})},
		{"name": "token_burn_summary", "description": "Summarize token burns (admin/maintainer).", "inputSchema": obj(gin.H{})},
		{"name": "a2a_directory", "description": "List local A2A cards and peers.", "inputSchema": obj(gin.H{})},
		{"name": "list_peers", "description": "List A2A peers.", "inputSchema": obj(gin.H{})},
		{"name": "create_peer", "description": "Register an A2A peer.", "inputSchema": obj(gin.H{"url": gin.H{"type": "string"}, "name": gin.H{"type": "string"}}, "url")},
		{"name": "send_peer", "description": "Submit a task toward an A2A peer.", "inputSchema": obj(gin.H{"id": gin.H{"type": "string"}, "payload": gin.H{"type": "object"}}, "id")},
		{"name": "poll_events", "description": "Poll buffered Hub events (MCP equivalent of /ws and /api/stream).", "inputSchema": obj(gin.H{"after_seq": gin.H{"type": "integer"}, "epoch": gin.H{"type": "string"}, "limit": gin.H{"type": "integer"}})},
	}...)
}

func oauthFail(c *gin.Context, code int, err, description string) {
	c.Header("Cache-Control", "no-store")
	c.JSON(code, gin.H{"error": err, "error_description": description})
}

func containsStr(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func strAny(v any) string {
	s, _ := v.(string)
	return s
}

func truthy(v any) bool {
	b, _ := v.(bool)
	return b
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

type errString string

func (e errString) Error() string { return string(e) }

// Record the operation and outcome, never arguments, credentials or payloads.
func (s *Server) auditRPC(c *gin.Context, session agentflow.AgentSession, action, outcome string, work bool) {
	a := s.flow().RecordRequest(session.ID, action, outcome, work)
	if a.AgentName != "" && a.Parent == "" {
		s.flow().TouchAgent(a.GrantID, a.AgentName, work)
	}
	_, err := s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: a.AccountID, TS: a.LastSeen, ActorRole: "mcp", Actor: a.AgentName, Action: "mcp." + action, Fields: mustJSON(gin.H{"session_id": a.ID, "grant_id": a.GrantID, "parent": a.Parent, "track": a.Track, "outcome": outcome})})
	if err != nil {
		_ = c.Error(err)
	}
	if action != "poll_events" {
		s.RT.Publish(a.AccountID, "agent", gin.H{"action": "activity"})
	}
}
