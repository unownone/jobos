package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
	"github.com/unownone/jobos/server/internal/telemetry"
)

const (
	cookieSession   = "hub_session"
	cookieCSRF      = "hub_csrf"
	cookieOAuthCSRF = "hub_oauth_csrf"
	candidateKey    = "candidate.yaml"
	resumeKey       = "candidate-resume.pdf"
)

type Server struct {
	verifyFirebase func(context.Context, string, string) (string, string, error)
	Cfg            config.Config
	DB             store.Store
	Blobs          blob.Store
	Cache          cache.Cache
	RT             *realtime.Hub
	Flow           *agentflow.Flow
	authMu         sync.Mutex
	authFails      map[string]*authBucket
	revs           sync.Map
}

func New(cfg config.Config, db store.Store, blobs blob.Store, c cache.Cache, rt *realtime.Hub) *Server {
	flow := agentflow.New()
	flow.SetBackend(flowBackend{db: db, ctx: context.Background()})
	_ = flow.Load(context.Background())
	return &Server{verifyFirebase: verifyFirebaseToken, Cfg: cfg, DB: db, Blobs: blobs, Cache: c, RT: rt, Flow: flow}
}

type principal struct {
	Role         string
	Actor        string
	UserID       string
	Track        string
	Kind         string
	Auth         string
	AccountID    string
	SessionID    string
	ControllerID string
}

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(telemetry.GinRecovery(), telemetry.GinRequest())
	r.Use(s.securityMiddleware)

	r.GET("/health", s.health)
	r.GET("/healthz", s.health)
	r.GET("/ready", s.ready)
	r.GET("/robots.txt", s.robotsTxt)
	r.HEAD("/robots.txt", s.robotsTxt)
	r.GET("/sitemap.xml", s.sitemapXML)
	r.HEAD("/sitemap.xml", s.sitemapXML)
	r.GET("/site.webmanifest", s.webManifest)
	r.GET("/llms.txt", s.briefing("llms.txt"))
	r.HEAD("/llms.txt", s.briefing("llms.txt"))
	r.GET("/.well-known/llms.txt", s.briefing("llms.txt"))
	r.HEAD("/.well-known/llms.txt", s.briefing("llms.txt"))
	r.GET("/agents.txt", s.briefing("agents.txt"))
	r.HEAD("/agents.txt", s.briefing("agents.txt"))
	r.GET("/.well-known/agents.txt", s.briefing("agents.txt"))
	r.HEAD("/.well-known/agents.txt", s.briefing("agents.txt"))
	r.GET("/.well-known/agent-card.json", s.agentCard(""))
	r.GET("/.well-known/agent.json", s.agentCard(""))
	r.GET("/a2a/agent-card.json", s.agentCard(""))
	r.GET("/a2a/:track/agent-card.json", func(c *gin.Context) { s.agentCard(c.Param("track"))(c) })
	r.GET("/a2a/:track/.well-known/agent-card.json", func(c *gin.Context) { s.agentCard(c.Param("track"))(c) })
	r.GET("/api/candidate/public", s.candidatePublic)
	r.GET("/api/candidate/status", s.candidateStatus)
	r.GET("/api/candidate/template", s.candidateTemplate)
	r.GET("/api/registry/catalog", s.catalog)
	r.GET("/api/auth/firebase", s.firebaseConfig)
	r.POST("/api/auth/firebase", s.firebaseAuth)
	r.GET("/api/auth/setup", s.authSetup)
	r.POST("/api/auth/bootstrap", s.bootstrap)
	r.POST("/api/auth/signup", s.signup)
	r.POST("/api/auth/login", s.login)

	r.POST("/a2a", s.a2a)
	r.POST("/a2a/:track", s.a2a)
	r.GET("/a2a", s.a2aInfo)
	s.mountAgent(r)
	s.mountResumeLink(r)

	authed := r.Group("/")
	authed.Use(s.requireAuth, s.candidateGate)
	authed.POST("/api/auth/logout", s.logout)
	authed.GET("/api/auth/me", s.me)
	authed.GET("/api/auth/readiness", s.readiness)
	authed.GET("/api/whoami", s.me)
	authed.GET("/api/meta", s.meta)
	authed.GET("/api/job-tags", s.listTagDefinitions)
	authed.POST("/api/job-tags", s.createTagDefinition)
	authed.PUT("/api/jobs/:id/tags", s.setJobTags)
	authed.POST("/api/queue/permit", s.takePermit)
	authed.GET("/api/workflow/:op", s.workflowAPI)
	authed.POST("/api/workflow/:op", s.workflowAPI)
	authed.POST("/api/jobs/:id/authorize", s.authorizeAction)
	authed.GET("/api/controllers", s.controllerAPI)
	authed.GET("/api/focus", s.focusAPI)
	authed.POST("/api/focus", s.focusAPI)
	authed.GET("/api/expiry-digest", s.expiryDigest)
	authed.GET("/api/expiry-alerts", s.expiryAlerts)
	authed.PUT("/api/expiry-alerts", s.expiryAlerts)
	authed.DELETE("/api/expiry-alerts", s.expiryAlerts)
	authed.GET("/api/jobs", s.listJobs)
	authed.POST("/api/jobs", s.createJob)
	authed.GET("/api/jobs/:id", s.getJob)
	authed.PATCH("/api/jobs/:id", s.patchJob)
	authed.DELETE("/api/jobs/:id", s.deleteJob)
	authed.POST("/api/jobs/:id/stop", s.stopJob)
	authed.POST("/api/jobs/:id/pause", s.pauseJob)
	authed.POST("/api/jobs/:id/resume", s.resumeJob)
	authed.GET("/api/events", s.listEvents)
	authed.GET("/api/hygiene", s.hygiene)
	authed.POST("/api/hygiene/vacuum", s.vacuum)
	authed.POST("/api/import", s.importJobs)
	authed.GET("/api/export/ledger", s.exportLedger)
	authed.GET("/api/dashboard", s.dashboard)
	authed.GET("/api/metrics", s.metrics)
	authed.GET("/api/agents", s.listAgents)
	authed.POST("/api/agents", s.createAgent)
	authed.POST("/api/agents/:id/rotate_key", s.rotateKey)
	authed.POST("/api/agents/:id/disable", s.disableAgent)
	authed.GET("/api/candidate", s.getCandidate)
	authed.PUT("/api/candidate", s.putCandidate)
	authed.POST("/api/resume-ai/source", s.resumeAPI)
	authed.POST("/api/resume-ai/variant", s.resumeAPI)
	authed.GET("/api/resume-ai/pdf", s.resumePreviewPDF)
	authed.GET("/api/candidate/resume", s.getResume)
	authed.PUT("/api/candidate/resume", s.putResume)
	authed.POST("/api/queue/push", s.queuePush)
	authed.POST("/api/queue/claim", s.queueClaim)
	authed.POST("/api/queue/ack/:id", s.queueAck)
	authed.POST("/api/queue/nack/:id", s.queueNack)
	authed.GET("/api/queue/mine", s.queueMine)
	authed.GET("/api/queue", s.queueList)
	authed.GET("/api/people", s.listPeople)
	authed.POST("/api/people", s.createPerson)
	authed.GET("/api/people/:id", s.getPerson)
	authed.PATCH("/api/people/:id", s.patchPerson)
	authed.GET("/api/memory/graph", s.memoryGraph)
	authed.GET("/api/memory/pods", s.memoryPods)
	authed.GET("/api/memory/recall", s.memoryRecall)
	authed.GET("/api/memory/items", s.listMemory)
	authed.GET("/api/memory/items/:id", s.getMemory)
	authed.POST("/api/memory/items", s.createMemory)
	authed.PATCH("/api/memory/items/:id", s.patchMemory)
	authed.DELETE("/api/memory/items/:id", s.deleteMemory)
	authed.POST("/api/memory/items/:id/solidify", s.solidifyMemory)
	authed.POST("/api/memory/items/:id/move", s.moveMemory)
	authed.POST("/api/messages", s.createMessage)
	authed.GET("/api/messages", s.listMessages)
	authed.POST("/api/messages/:id/read", s.readMessage)
	authed.POST("/api/presence/heartbeat", s.heartbeat)
	authed.GET("/api/presence", s.listPresence)
	authed.GET("/api/presence/:id", s.getPresence)
	authed.GET("/api/users", s.listUsers)
	authed.GET("/api/loops/recipes", s.listLoopRecipes)
	authed.GET("/api/loops/recipes/:lane", s.getLoopRecipe)
	authed.PUT("/api/loops/recipes/:lane", s.putLoopRecipe)
	authed.GET("/api/registry/skills", s.listSkills)
	authed.GET("/api/registry/skills/:id", s.getSkill)
	authed.PATCH("/api/registry/skills/:id", s.patchSkill)
	authed.POST("/api/registry/skills", s.createSkill)
	authed.POST("/api/registry/recordings", s.createRecording)
	authed.GET("/api/registry/recordings", s.listRecordings)
	authed.GET("/api/registry/recordings/:id", s.getRecording)
	authed.POST("/api/registry/recordings/:id/proctor", s.proctorRecording)
	authed.POST("/api/registry/recordings/:id/promote", s.promoteRecording)
	authed.POST("/api/registry/recordings/:id/decline", s.declineRecording)
	authed.POST("/api/registry/seed", s.seedSkills)
	authed.POST("/api/registry/skills/:id/fork", s.forkSkill)
	authed.GET("/api/registry/mcps", s.listMCPs)
	authed.GET("/api/registry/mcps/:id", s.getMCP)
	authed.GET("/api/onboarding", s.onboarding)
	authed.GET("/api/docs/*path", s.getDoc)
	authed.GET("/api/skills/:name/*file", s.getSkillFile)
	authed.GET("/api/mcp/example.json", func(c *gin.Context) { s.sendRepo(c, "mcp/mcp.example.json") })
	authed.GET("/api/mcp/hosted/*name", func(c *gin.Context) {
		s.sendRepo(c, "mcp/hosted/"+strings.TrimPrefix(c.Param("name"), "/"))
	})
	authed.GET("/api/scripts/:name", func(c *gin.Context) { s.sendRepo(c, "scripts/"+c.Param("name")) })
	authed.GET("/api/packs/current/skills.zip", s.skillsZip)
	authed.POST("/api/packs/rebuild", s.rebuildPack)
	authed.POST("/api/metrics/token_burn", s.addBurn)
	authed.GET("/api/metrics/token_burn", s.listBurns)
	authed.GET("/api/metrics/summary", s.burnSummary)
	authed.GET("/api/a2a/directory", s.a2aDirectory)
	authed.GET("/api/a2a/peers", s.listPeers)
	authed.POST("/api/a2a/peers", s.createPeer)
	authed.POST("/api/a2a/peers/:id/send", s.sendPeer)
	authed.GET("/api/stream", s.stream)
	authed.GET("/ws", s.socket)
	s.serveSPA(r)
	return r
}

func (s *Server) serveSPA(r *gin.Engine) {
	root := strings.TrimSpace(s.Cfg.WebRoot)
	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") || path == "/api" || strings.HasPrefix(path, "/oauth/") || strings.HasPrefix(path, "/mcp") || strings.HasPrefix(path, "/a2a") || strings.HasPrefix(path, "/ws") || strings.HasPrefix(path, "/.well-known/") {
			if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && c.Request.Method != http.MethodOptions {
				c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
				return
			}
			c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
			return
		}
		if root == "" {
			c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
			return
		}
		file, ok := spaFile(root, path)
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
			return
		}
		if filepath.Base(file) == "index.html" {
			status := http.StatusOK
			if !spaRoute(path) {
				status = http.StatusNotFound
			}
			serveIndexHTML(c, file, status)
			return
		}
		c.File(file)
	})
}

func spaRoute(path string) bool {
	switch path {
	case "/", "/start", "/login", "/signin", "/home", "/agents", "/board", "/onboarding", "/profile", "/loops":
		return true
	}
	return strings.HasPrefix(path, "/admin") || strings.HasPrefix(path, "/assets/")
}

func spaFile(root, urlPath string) (string, bool) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	rel := strings.TrimPrefix(filepath.Clean("/"+urlPath), "/")
	full := filepath.Join(rootAbs, rel)
	fullAbs, err := filepath.Abs(full)
	if err != nil || (fullAbs != rootAbs && !strings.HasPrefix(fullAbs, rootAbs+string(os.PathSeparator))) {
		return "", false
	}
	if info, err := os.Stat(fullAbs); err == nil && !info.IsDir() {
		return fullAbs, true
	}
	index := filepath.Join(rootAbs, "index.html")
	if _, err := os.Stat(index); err != nil {
		return "", false
	}
	return index, true
}

func serveIndexHTML(c *gin.Context, file string, status int) {
	raw, err := os.ReadFile(file)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
		return
	}
	html := string(raw)
	robots := "index, follow"
	if status != http.StatusOK || !publicIndexPath(c.Request.URL.Path) {
		robots = "noindex, nofollow"
		c.Header("X-Robots-Tag", robots)
	}
	html = strings.Replace(html, `name="robots" content="index, follow"`, `name="robots" content="`+robots+`"`, 1)
	c.Data(status, "text/html; charset=utf-8", []byte(html))
}

func publicIndexPath(path string) bool {
	// The login and start aliases serve the same document as the public
	// homepage. They stay reachable but are not independent search results.
	return path == "/"
}

func (s *Server) robotsTxt(c *gin.Context) {
	origin := strings.TrimRight(s.seoOrigin(c), "/")
	body := "User-agent: *\nAllow: /$\nAllow: /login\nAllow: /signin\nDisallow: /api/\nDisallow: /oauth/\nDisallow: /mcp\nDisallow: /home\nDisallow: /board\nDisallow: /agents\nDisallow: /onboarding\nDisallow: /profile\nDisallow: /admin\nDisallow: /loops\nSitemap: " + origin + "/sitemap.xml\n"
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(body))
}

func (s *Server) webManifest(c *gin.Context) {
	root := strings.TrimSpace(s.Cfg.WebRoot)
	if root == "" {
		c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
		return
	}
	file, ok := spaFile(root, "/site.webmanifest")
	if !ok || filepath.Base(file) != "site.webmanifest" {
		c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
		return
	}
	c.Header("Content-Type", "application/manifest+json")
	c.File(file)
}

func (s *Server) sitemapXML(c *gin.Context) {
	origin := strings.TrimRight(s.seoOrigin(c), "/")
	body := `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>` + origin + `/</loc></url>
</urlset>
`
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(body))
}

// seoOrigin is the crawl origin for this Hub. jobs.ikr.one stays on that host
// even when HUB_PUBLIC_URL points at the portfolio site.
func (s *Server) seoOrigin(c *gin.Context) string {
	host := strings.ToLower(strings.TrimSpace(c.Request.Host))
	if host == "jobs.ikr.one" || strings.HasPrefix(host, "jobs.ikr.one:") {
		return "https://jobs.ikr.one"
	}
	return strings.TrimRight(s.publicURL(c), "/")
}

func (s *Server) requireAuth(c *gin.Context) {
	p, err := s.authenticate(c)
	if err != nil {
		status := http.StatusUnauthorized
		var he *httpError
		if errors.As(err, &he) {
			status = he.code
		}
		telemetry.NoteFail(c, err.Error())
		c.AbortWithStatusJSON(status, gin.H{"detail": err.Error()})
		return
	}
	c.Set("principal", p)
	c.Next()
}

type httpError struct {
	code int
	msg  string
}

func (e *httpError) Error() string { return e.msg }

func fail(c *gin.Context, code int, msg string) {
	if code >= 500 {
		msg = scrubPublic(msg)
	}
	telemetry.NoteFail(c, msg)
	c.JSON(code, gin.H{"detail": msg})
}

func principalFrom(c *gin.Context) principal {
	v, _ := c.Get("principal")
	p, _ := v.(principal)
	return p
}

func (s *Server) authenticate(c *gin.Context) (principal, error) {
	bearer := bearerToken(c)
	if bearer != "" {
		if strings.HasPrefix(bearer, "jh_boot_") || strings.HasPrefix(bearer, "jh_inv_") {
			return principal{}, &httpError{http.StatusUnauthorized, "this key cannot authenticate API calls"}
		}
		if p, ok := s.cachedPrincipal(c, bearer); ok {
			return p, nil
		}
		key, err := s.DB.APIKeyByHash(c.Request.Context(), hash(bearer))
		if err != nil || key.RevokedAt != "" {
			return principal{}, &httpError{http.StatusUnauthorized, "invalid API key"}
		}
		user, err := s.DB.User(c.Request.Context(), key.UserID)
		if err != nil || user.DisabledAt != "" {
			return principal{}, &httpError{http.StatusUnauthorized, "invalid API key"}
		}
		s.storeKey(c, bearer, user)
		return principalFromUser(user, authKind(user.Kind), c.GetHeader("X-Actor")), nil
	}
	role := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Role")))
	token := strings.TrimSpace(c.GetHeader("X-Token"))
	if role != "" && token != "" {
		expected := s.Cfg.CompatTokens[role]
		if expected == "" {
			return principal{}, &httpError{http.StatusServiceUnavailable, "role token is not configured"}
		}
		if !constEq(token, expected) {
			return principal{}, &httpError{http.StatusUnauthorized, "invalid token for role"}
		}
		track := map[string]string{"discovery": "discovery", "apply": "application", "outreach": "outreach", "maintenance": "maintenance"}[role]
		return principal{
			Role: role, Actor: c.GetHeader("X-Actor"), Track: track, Kind: "compat", Auth: "compat_role", AccountID: "acc_compat",
		}, nil
	}
	raw, err := c.Cookie(cookieSession)
	if err != nil || raw == "" {
		return principal{}, &httpError{http.StatusUnauthorized, "missing credentials"}
	}
	if p, ok := s.cachedSession(c, raw); ok {
		return p, nil
	}
	sess, err := s.DB.SessionByHash(c.Request.Context(), hash(raw))
	if err != nil {
		return principal{}, &httpError{http.StatusUnauthorized, "invalid session"}
	}
	if sess.ExpiresAt < now() || sessionIdleExpired(sess.LastSeen) {
		_ = s.DB.DeleteSession(c.Request.Context(), sess.ID)
		return principal{}, &httpError{http.StatusUnauthorized, "session expired"}
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && !s.sessionCSRFValid(c, sess.CSRFHash) {
		return principal{}, &httpError{http.StatusForbidden, "missing or invalid X-CSRF"}
	}
	user, err := s.DB.User(c.Request.Context(), sess.UserID)
	if err != nil || user.DisabledAt != "" {
		return principal{}, &httpError{http.StatusUnauthorized, "invalid session"}
	}
	// A background push must not extend an idle sign-in.
	if c.Request.URL.Path == "/api/expiry-digest" && c.Query("push") == "1" {
		p := principalFromUser(user, "session", "")
		p.SessionID = sess.ID
		return p, nil
	}
	sess.LastSeen = now()
	_ = s.DB.SaveSession(c.Request.Context(), sess)
	s.storeSession(c, raw, sess, user)
	csrfCookie, _ := c.Cookie(cookieCSRF)
	if csrfCookie != "" {
		s.writeSessionCookies(c, raw, csrfCookie)
	} else {
		secure := cookieSecure(c, s.Cfg.PublicURL)
		setCookie(c, cookieSession, raw, int(sessionIdle.Seconds()), true, http.SameSiteLaxMode, secure)
	}
	p := principalFromUser(user, "session", "")
	p.SessionID = sess.ID
	return p, nil
}

// sessionCSRFValid accepts the SPA header or, only for the OAuth consent
// form, the _csrf field that matches the hub_oauth_csrf cookie. The consent
// page is a browser form POST, which cannot set X-CSRF.
func (s *Server) sessionCSRFValid(c *gin.Context, csrfHash string) bool {
	cookie, _ := c.Cookie(cookieCSRF)
	header := c.GetHeader("X-CSRF")
	if cookie != "" && header != "" && constEq(cookie, header) && csrfHash == hash(header) {
		return true
	}
	if c.Request.Method != http.MethodPost || c.Request.URL.Path != "/oauth/authorize" {
		return false
	}
	if err := c.Request.ParseForm(); err != nil {
		return false
	}
	formToken := c.Request.PostForm.Get("_csrf")
	oauthCookie, err := c.Cookie(cookieOAuthCSRF)
	if err != nil || formToken == "" || oauthCookie == "" || !constEq(formToken, oauthCookie) {
		return false
	}
	return true
}

func authKind(kind string) string {
	switch kind {
	case "admin":
		return "admin_key"
	case "owner":
		return "owner_key"
	default:
		return "agent_key"
	}
}

func principalFromUser(u store.User, auth, actor string) principal {
	role := "maintenance"
	track := u.Track
	switch u.Kind {
	case "admin":
		role, track = "admin", ""
	case "owner", "agent":
		role = map[string]string{"discovery": "discovery", "application": "apply", "outreach": "outreach", "maintenance": "maintenance"}[u.Track]
	}
	if actor == "" {
		actor = u.DisplayName
		if actor == "" {
			actor = u.Email
		}
	}
	return principal{Role: role, Actor: actor, UserID: u.ID, Track: track, Kind: u.Kind, Auth: auth, AccountID: u.AccountID}
}

func bearerToken(c *gin.Context) string {
	if v := strings.TrimSpace(c.GetHeader("X-Hub-Key")); v != "" {
		return v
	}
	h := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if q := strings.TrimSpace(c.Query("access_token")); q != "" {
		return q
	}
	return ""
}

func (s *Server) candidateGate(c *gin.Context) {
	if openWithoutCandidate(c.Request.URL.Path) {
		c.Next()
		return
	}
	p := principalFrom(c)
	if p.AccountID == "" || p.AccountID == "acc_compat" {
		c.Next()
		return
	}
	if s.onboarded(c, p.AccountID) {
		c.Next()
		return
	}
	c.AbortWithStatusJSON(http.StatusConflict, gin.H{"detail": candidateRequiredBody()})
}

func candidateRequiredBody() gin.H {
	return gin.H{
		"code":           "candidate_required",
		"message":        "Onboard the candidate profile before using the Hub. Do not invent one.",
		"onboarding_url": "/onboarding",
	}
}

func openWithoutCandidate(path string) bool {
	switch path {
	case "/api/resume-ai/source", "/api/resume-ai/variant", "/api/resume-ai/pdf", "/api/auth/logout", "/api/auth/me", "/api/whoami", "/api/candidate", "/api/candidate/resume", "/api/candidate/public", "/api/candidate/status", "/api/candidate/template", "/api/registry/catalog":
		return true
	default:
		return false
	}
}

func (s *Server) onboarded(c *gin.Context, accountID string) bool {
	key := "cand:" + accountID
	if raw, ok, err := s.Cache.Get(c.Request.Context(), key); err == nil && ok {
		return len(raw) == 1 && raw[0] == '1'
	}
	obj, err := s.Blobs.Get(c.Request.Context(), accountID, candidateKey)
	on := err == nil && profileMissing(string(obj.Content)) == ""
	val := []byte("0")
	if on {
		val = []byte("1")
	}
	_ = s.Cache.Set(c.Request.Context(), key, val, candidateTTL)
	return on
}

func realCandidate(text string) bool {
	return profileMissing(text) == ""
}

func (s *Server) setSession(c *gin.Context, user store.User) error {
	token := "sess_" + random(24)
	csrf := random(18)
	err := s.DB.CreateSession(c.Request.Context(), store.Session{
		ID: newID("ses_"), AccountID: user.AccountID, UserID: user.ID,
		TokenHash: hash(token), CSRFHash: hash(csrf),
		ExpiresAt: time.Now().UTC().Add(sessionAbsolute).Format(time.RFC3339),
		LastSeen:  now(),
	})
	if err != nil {
		return err
	}
	s.writeSessionCookies(c, token, csrf)
	return nil
}

// cookieSecure prefers the live hop, then falls back to HUB_PUBLIC_URL.
// X-Forwarded-Proto=http keeps local/plain hops non-Secure even when the
// configured public URL is https. When the proxy omits the header (TLS
// terminated upstream), PublicURL still marks cookies Secure.
func cookieSecure(c *gin.Context, publicURL string) bool {
	switch strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))) {
	case "https":
		return true
	case "http":
		return false
	}
	if c.Request.TLS != nil {
		return true
	}
	return strings.HasPrefix(publicURL, "https://")
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newID(prefix string) string { return prefix + random(8) }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func constEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

func (s *Server) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) ready(c *gin.Context) {
	dbOK := s.DB.Ping(c.Request.Context()) == nil
	code := http.StatusOK
	body := gin.H{"ok": dbOK, "ready": dbOK}
	if !dbOK {
		code = http.StatusServiceUnavailable
		body["ok"] = false
	}
	c.JSON(code, body)
}

func (s *Server) authSetup(c *gin.Context) {
	_, err := s.DB.FirstAdmin(c.Request.Context())
	boot := err == nil
	next := "login"
	if !boot {
		next = "signup"
	}
	c.JSON(http.StatusOK, gin.H{"admin_bootstrapped": boot, "next_step": next, "signup_open": !boot || s.Cfg.OpenSignup})
}

func (s *Server) readiness(c *gin.Context) {
	p := principalFrom(c)
	body := s.healthBody(c, false)
	state := s.candidateState(c, p.AccountID)
	body["candidate_onboarded"] = state["onboarded"]
	body["resume_present"] = state["resume_present"]
	body["ready_for_agents"] = state["ready_for_agents"]
	body["next_step"] = state["next_step"]
	body["account_id"] = p.AccountID
	c.JSON(http.StatusOK, body)
}

func (s *Server) healthBody(c *gin.Context, ready bool) gin.H {
	dbOK := s.DB.Ping(c.Request.Context()) == nil
	admin, err := s.DB.FirstAdmin(c.Request.Context())
	boot := err == nil && admin.ID != ""
	account := ""
	if boot {
		account = admin.AccountID
	}
	state := s.candidateState(c, account)
	next := state["next_step"]
	if !boot {
		next = "signup"
	}
	roles := make([]string, 0, len(s.Cfg.CompatTokens))
	for role := range s.Cfg.CompatTokens {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	allRoles := map[string]bool{"discovery": true, "apply": true, "outreach": true, "admin": true, "maintenance": true}
	for _, role := range roles {
		delete(allRoles, role)
	}
	body := gin.H{
		"ok": true, "db": dbOK, "store": s.DB.Name(), "cache": s.Cache.Name(), "blob": s.Blobs.Name(),
		"queue": "postgres-table", "rabbitmq": false,
		"roles_configured": roles, "all_roles_configured": len(allRoles) == 0,
		"admin_bootstrapped": boot, "candidate_onboarded": state["onboarded"],
		"resume_present": state["resume_present"], "ready_for_agents": boot && state["ready_for_agents"] == true,
		"next_step": next,
	}
	if ready {
		body["ready"] = dbOK
		if !dbOK {
			body["ok"] = false
		}
	}
	return body
}

func (s *Server) candidateState(c *gin.Context, account string) gin.H {
	present := false
	onboarded := false
	resume := false
	source := "missing"
	if account != "" {
		if obj, err := s.Blobs.Get(c.Request.Context(), account, candidateKey); err == nil && len(obj.Content) > 0 {
			present = true
			source = "blob"
			onboarded = realCandidate(string(obj.Content))
		}
		if _, err := s.Blobs.Get(c.Request.Context(), account, resumeKey); err == nil {
			resume = true
		}
	}
	next := "onboarding"
	if onboarded && resume {
		next = "ready"
	} else if onboarded {
		next = "resume"
	}
	missing := []string{}
	if !onboarded {
		missing = []string{"name"}
	}
	return gin.H{
		"present": present, "onboarded": onboarded, "resume_present": resume,
		"ready_for_agents": onboarded && resume, "missing": missing,
		"onboarding_url": "/onboarding", "next_step": next, "source": source,
	}
}

func (s *Server) briefing(name string) gin.HandlerFunc {
	return func(c *gin.Context) {
		body := fallbackBriefing(name, s.publicURL(c))
		if s.Cfg.RepoRoot != "" {
			if raw, err := os.ReadFile(s.Cfg.RepoRoot + "/" + name); err == nil {
				body = strings.ReplaceAll(string(raw), "{{HUB_URL}}", s.publicURL(c))
			}
		}
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(body))
	}
}

func (s *Server) publicURL(c *gin.Context) string {
	if s.Cfg.PublicURL != "" {
		return s.Cfg.PublicURL
	}
	// Invite join_url / MCP paste origins must not trust client-controlled
	// X-Forwarded-Host (open redirect / phishing). Set HUB_PUBLIC_URL or
	// HUB_PUBLIC_HOST in production. Fall back to Request.Host only.
	host := c.Request.Host
	scheme := "http"
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		if i := strings.IndexByte(proto, ','); i >= 0 {
			proto = strings.TrimSpace(proto[:i])
		}
		if strings.EqualFold(proto, "https") {
			scheme = "https"
		}
	} else if c.Request.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + host
}

func fallbackBriefing(name, hub string) string {
	if name == "agents.txt" {
		return "jobOS agent playbook\nHub: " + hub + "\nCurl " + hub + "/llms.txt then authorize + use /mcp.\n"
	}
	return "jobOS\nHub origin: " + hub + "\nGET /health  GET /api/candidate/public  GET /api/registry/catalog\n"
}

func (s *Server) agentCard(track string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"name": "jobOS", "protocolVersion": "0.3.0", "track": track,
			"url": s.publicURL(c) + "/a2a",
		})
	}
}

func (s *Server) a2aInfo(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"protocol": "a2a", "jsonrpc": "/a2a", "version": "0.3.0"})
}

func (s *Server) bootstrap(c *gin.Context) {
	if s.firebaseConfigured() {
		fail(c, 403, "Use Google sign-in or link your legacy account at /login")
		return
	}
	if s.Cfg.BootstrapToken == "" {
		fail(c, 404, "bootstrap is not configured")
		return
	}
	var body struct {
		Token     string `json:"token"`
		Bootstrap string `json:"bootstrap"`
		Email     string `json:"email"`
		Password  string `json:"password"`
	}
	if err := c.BindJSON(&body); err != nil {
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		token = strings.TrimSpace(body.Bootstrap)
	}
	if auth := c.GetHeader("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		token = strings.TrimSpace(auth[7:])
	}
	for _, header := range []string{"X-Hub-Key", "X-Bootstrap-Token"} {
		if value := strings.TrimSpace(c.GetHeader(header)); value != "" {
			token = value
		}
	}
	used, _ := s.DB.GetKV(c.Request.Context(), "bootstrap.used")
	if used == "1" {
		fail(c, 403, "signup closed; log in")
		return
	}
	expected := s.Cfg.BootstrapToken
	if !strings.HasPrefix(token, "jh_boot_") && strings.HasPrefix(expected, "jh_boot_") {
		token = "jh_boot_" + token
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		fail(c, 403, "invalid or used bootstrap token")
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if !strings.Contains(email, "@") {
		fail(c, 422, "email is required")
		return
	}
	if msg := passwordProblem(body.Password); msg != "" {
		fail(c, 422, msg)
		return
	}
	username := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' {
			return r
		}
		return -1
	}, strings.Split(email, "@")[0])
	if len(username) < 3 {
		username = "admin" + newID("")[:8]
	}
	if _, _, err := s.DB.AccountByUsername(c.Request.Context(), username); err == nil {
		username = username + newID("")[:6]
	}
	pw, err := hashPassword(body.Password)
	if err != nil {
		fail(c, 500, "could not hash password")
		return
	}
	acc := store.Account{ID: newID("acc_"), Username: username, PasswordHash: pw, CreatedAt: now()}
	user := store.User{ID: newID("usr_"), AccountID: acc.ID, Kind: "admin", Email: email, DisplayName: "admin", PasswordHash: pw, Metadata: []byte("{}"), CreatedAt: now()}
	if err := s.DB.CreateAccount(c.Request.Context(), acc, user); err != nil {
		fail(c, 500, err.Error())
		return
	}
	_ = s.DB.PutKV(c.Request.Context(), "bootstrap.used", "1", now())
	if err := s.setSession(c, user); err != nil {
		fail(c, 500, "Session creation failed")
		return
	}
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: acc.ID, TS: now(), ActorRole: "admin", Actor: email, Action: "bootstrap"})
	c.JSON(http.StatusOK, gin.H{"ok": true, "admin_bootstrapped": true, "user": publicUser(user)})
}

func (s *Server) signup(c *gin.Context) {
	if s.firebaseConfigured() {
		fail(c, 403, "Use Google sign-in or link your legacy account at /login")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BindJSON(&body); err != nil {
		return
	}
	username, uerr := normalizeUsername(body.Username)
	if uerr != "" {
		fail(c, 422, uerr)
		return
	}
	if msg := passwordProblem(body.Password); msg != "" {
		fail(c, 422, msg)
		return
	}
	if s.authLocked(c, "signup", username) {
		failAuthLimited(c)
		return
	}
	if _, _, err := s.DB.AccountByUsername(c.Request.Context(), username); err == nil {
		fail(c, 409, "username already exists")
		return
	}
	if !s.signupOpen(c) {
		s.noteAuthFailure(c, "signup", username)
		fail(c, 403, "signup is closed")
		return
	}
	pw, err := hashPassword(body.Password)
	if err != nil {
		fail(c, 500, "could not hash password")
		return
	}
	acc := store.Account{ID: newID("acc_"), Username: username, PasswordHash: pw, CreatedAt: now()}
	user := store.User{ID: newID("usr_"), AccountID: acc.ID, Kind: "admin", DisplayName: username, PasswordHash: pw, Metadata: []byte("{}"), CreatedAt: now()}
	if err := s.DB.CreateAccount(c.Request.Context(), acc, user); err != nil {
		if errors.Is(err, store.ErrConflict) {
			fail(c, 409, "username already exists")
			return
		}
		fail(c, 500, err.Error())
		return
	}
	if err := s.setSession(c, user); err != nil {
		fail(c, 500, "Session creation failed")
		return
	}
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: acc.ID, TS: now(), ActorRole: "admin", Actor: username, Action: "signup"})
	c.JSON(http.StatusOK, gin.H{"ok": true, "csrf": c.GetHeader("X-CSRF"), "account": gin.H{"id": acc.ID, "username": acc.Username}, "user": publicUser(user)})
}

func (s *Server) signupOpen(c *gin.Context) bool {
	if s.Cfg.OpenSignup {
		return true
	}
	_, err := s.DB.FirstAdmin(c.Request.Context())
	return err != nil
}

func publicUser(u store.User) gin.H {
	return gin.H{"id": u.ID, "account_id": u.AccountID, "kind": u.Kind, "track": u.Track, "email": u.Email, "display_name": u.DisplayName, "disabled_at": u.DisabledAt}
}

func (s *Server) login(c *gin.Context) {
	if s.firebaseConfigured() {
		fail(c, 403, "Use Google sign-in or link your legacy account at /login")
		return
	}
	var body struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.BindJSON(&body); err != nil {
		return
	}
	ident := strings.TrimSpace(body.Username)
	if ident == "" {
		ident = strings.TrimSpace(body.Email)
	}
	if ident == "" {
		fail(c, 422, "username or email is required")
		return
	}
	ident = normalizeLogin(ident)
	if s.authLocked(c, "login", ident) {
		failAuthLimited(c)
		return
	}
	// Password hashes stay on store structs (json:"-" only affects JSON). Login
	// reads them straight from the DB/memory store — never via Redis/JSON cache.
	acc, user, pwHash, err := s.credentialsForLogin(c.Request.Context(), ident)
	if err != nil || user.DisabledAt != "" || !checkPassword(pwHash, body.Password) {
		if s.noteAuthFailure(c, "login", ident) {
			failAuthLimited(c)
			return
		}
		fail(c, 401, "invalid username or password")
		return
	}
	s.clearAuthFailures(c, "login", ident)
	if err := s.setSession(c, user); err != nil {
		fail(c, 500, "Session creation failed")
		return
	}
	actor := user.DisplayName
	if actor == "" {
		actor = user.Email
	}
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: acc.ID, TS: now(), ActorRole: "admin", Actor: actor, Action: "login"})
	c.JSON(http.StatusOK, gin.H{"ok": true, "csrf": c.GetHeader("X-CSRF"), "user": publicUser(user), "account": gin.H{"id": acc.ID, "username": acc.Username}})
}

// credentialsForLogin returns account + admin/user and the password hash to
// verify. Prefer the account hash; fall back to the user hash (email login /
// older rows). Hash values come from store Scan/maps, not JSON unmarshaling.
func (s *Server) credentialsForLogin(ctx context.Context, ident string) (store.Account, store.User, string, error) {
	acc, user, err := s.DB.AccountByUsername(ctx, ident)
	if err == nil {
		hash := acc.PasswordHash
		if hash == "" {
			hash = user.PasswordHash
		}
		return acc, user, hash, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.Account{}, store.User{}, "", err
	}
	user, err = s.DB.UserByEmail(ctx, ident)
	if err != nil {
		return store.Account{}, store.User{}, "", err
	}
	acc, err = s.DB.Account(ctx, user.AccountID)
	if err != nil {
		return store.Account{}, store.User{}, "", err
	}
	hash := acc.PasswordHash
	if hash == "" {
		hash = user.PasswordHash
	}
	return acc, user, hash, nil
}

func (s *Server) logout(c *gin.Context) {
	p := principalFrom(c)
	if raw, err := c.Cookie(cookieSession); err == nil {
		s.dropSession(c, raw)
	}
	if p.SessionID != "" {
		_ = s.DB.DeleteSession(c.Request.Context(), p.SessionID)
	}
	s.clearSessionCookies(c)
	c.JSON(http.StatusOK, gin.H{"ok": true, "role": p.Role})
}

func (s *Server) me(c *gin.Context) {
	p := principalFrom(c)
	out := gin.H{
		"role": p.Role, "actor": p.Actor, "user_id": p.UserID, "track": p.Track, "kind": p.Kind,
		"auth": p.Auth, "compat": p.Auth == "compat_role", "account_id": p.AccountID,
	}
	for k, v := range capabilities(p.Role) {
		out[k] = v
	}
	if p.UserID != "" {
		if u, err := s.DB.User(c.Request.Context(), p.UserID); err == nil {
			out["user"] = publicUser(u)
			if s.firebaseEnabled() {
				if key, err := s.DB.FirebaseUID(c.Request.Context(), p.UserID); err == nil {
					if uid := rawFirebaseUID(key, s.Cfg.FirebaseProjectID); uid != "" {
						out["firebaseUid"] = uid
						if _, ok := s.DB.(*store.Postgres); ok && s.Cfg.FirestoreBoardSync && p.SessionID != "" {
							out["boardSignal"] = gin.H{"uid": uid, "projectId": s.Cfg.FirebaseProjectID, "authDomain": s.Cfg.FirebaseProjectID + ".firebaseapp.com", "apiKey": s.Cfg.FirebaseAPIKey}
						}
					}
				}
			}
		}
	}
	if raw, err := c.Cookie(cookieCSRF); err == nil && raw != "" {
		out["csrf"] = raw
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) meta(c *gin.Context) {
	p := principalFrom(c)
	c.JSON(http.StatusOK, gin.H{
		"statuses": statuses, "apply_kinds": applyKinds, "roles": []string{"discovery", "apply", "outreach", "admin", "maintenance"},
		"tracks":       []string{"discovery", "application", "outreach", "maintenance"},
		"capabilities": capabilities(p.Role), "queue_kinds": queueKinds, "queue_lease_m": 15,
		"heartbeat_s": 10, "store": s.DB.Name(), "cache": s.Cache.Name(), "blob": s.Blobs.Name(),
		"rabbitmq":            false,
		"streams":             gin.H{"sse": "/api/stream", "websocket": "/ws"},
		"candidate_onboarded": s.onboarded(c, p.AccountID),
		"registry":            "/api/registry/skills",
		"loops":               "/api/loops/recipes",
	})
}

func (s *Server) invalidateJobs(c *gin.Context, accountID string) {
	s.bumpRev(accountID)
	_ = s.Cache.DeletePrefix(c.Request.Context(), "jobs:"+accountID+":")
	_ = s.Cache.DeletePrefix(c.Request.Context(), "metrics:"+accountID)
}

func (s *Server) invalidateRegistry(c *gin.Context, accountID string) {
	s.bumpRev(accountID)
	_ = s.Cache.DeletePrefix(c.Request.Context(), "skills:"+accountID+":")
	_ = s.Cache.DeletePrefix(c.Request.Context(), "mcps:"+accountID+":")
	_ = s.Cache.DeletePrefix(c.Request.Context(), "metrics:"+accountID)
}

func (s *Server) invalidateLoops(c *gin.Context, accountID string) {
	s.bumpRev(accountID)
	_ = s.Cache.DeletePrefix(c.Request.Context(), "loops:"+accountID)
}

var wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

func (s *Server) socket(c *gin.Context) {
	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	p := principalFrom(c)
	id, ch := s.RT.Subscribe(p.AccountID)
	defer s.RT.Unsubscribe(id)
	_ = conn.WriteJSON(gin.H{"event": "hello", "data": gin.H{"account_id": p.AccountID, "user_id": p.UserID}})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var frame struct {
				Type   string `json:"type"`
				Status string `json:"status"`
				TaskID string `json:"task_id"`
			}
			if json.Unmarshal(msg, &frame) == nil && frame.Type == "heartbeat" && p.UserID != "" {
				status := frame.Status
				if status == "" {
					status = "active"
				}
				_ = s.DB.SavePresence(c.Request.Context(), store.Presence{
					AccountID: p.AccountID, UserID: p.UserID, Status: status, TaskID: frame.TaskID, LastBeat: now(),
				})
				s.RT.Publish(p.AccountID, "presence", gin.H{"user_id": p.UserID, "status": status})
			}
		}
	}()
	for {
		select {
		case <-done:
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		}
	}
}

func (s *Server) stream(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	p := principalFrom(c)
	id, ch := s.RT.Subscribe(p.AccountID)
	defer s.RT.Unsubscribe(id)
	_, _ = c.Writer.Write([]byte(": connected\n\n"))
	c.Writer.Flush()
	c.Stream(func(w io.Writer) bool {
		select {
		case <-c.Request.Context().Done():
			return false
		case msg, ok := <-ch:
			if !ok {
				return false
			}
			_, _ = w.Write([]byte("data: "))
			_, _ = w.Write(msg)
			_, _ = w.Write([]byte("\n\n"))
			return true
		}
	})
}
