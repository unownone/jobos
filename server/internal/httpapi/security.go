package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	sessionAbsolute = 7 * 24 * time.Hour
	sessionIdle     = 12 * time.Hour
)

// securityMiddleware sets browser-hardening headers and a strict CORS allow-list.
// Same-origin Hub pages do not need CORS. A reflected Origin is never paired
// with Access-Control-Allow-Credentials.
func (s *Server) securityMiddleware(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
	c.Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	c.Header("Content-Security-Policy", s.contentSecurityPolicy(c))
	if cookieSecure(c, s.Cfg.PublicURL) {
		c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	if origin != "" && s.originAllowed(origin) {
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Access-Control-Allow-Credentials", "true")
		c.Header("Vary", "Origin")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF, X-Hub-Key, Mcp-Session-Id, MCP-Protocol-Version")
		c.Header("Access-Control-Expose-Headers", "Mcp-Session-Id, WWW-Authenticate, X-CSRF")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	}
	if c.Request.Method == http.MethodOptions {
		if origin != "" && !s.originAllowed(origin) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	c.Next()
}

func (s *Server) contentSecurityPolicy(c *gin.Context, formSources ...string) string {
	formAction := "'self'"
	if origin := documentOrigin(c, s.Cfg.PublicURL); origin != "" {
		formAction += " " + origin
	}
	for _, src := range formSources {
		if src != "" {
			formAction += " " + src
		}
	}
	return "default-src 'self'; base-uri 'self'; form-action " + formAction + "; frame-ancestors 'none'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'"
}

// cspFormSource is the origin Chrome must see in form-action before it will
// follow the 302 from the consent POST. form-action is enforced on that
// redirect, and the allowed list is the consent document's policy.
func cspFormSource(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !cspScheme(parsed.Scheme) {
		return ""
	}
	switch parsed.Scheme {
	case "javascript", "data", "file", "vbscript":
		return ""
	}
	if parsed.Host != "" {
		if strings.ContainsAny(parsed.Host, " ;\"'\\") {
			return ""
		}
		return parsed.Scheme + "://" + parsed.Host
	}
	// cursor:/callback has a scheme and a path, no authority. CSP can name
	// that shape only as a scheme source. http and https stay host-only so a
	// path-only URL cannot allow every site on that scheme.
	if parsed.Scheme == "http" || parsed.Scheme == "https" || (parsed.Path == "" && parsed.Opaque == "") {
		return ""
	}
	return parsed.Scheme + ":"
}

func cspScheme(scheme string) bool {
	if scheme == "" {
		return false
	}
	for i, r := range scheme {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return true
}

func documentOrigin(c *gin.Context, publicURL string) string {
	host := strings.TrimSpace(c.Request.Host)
	if host == "" || strings.ContainsAny(host, " ;\"'\\") {
		return ""
	}
	scheme := "http"
	if cookieSecure(c, publicURL) {
		scheme = "https"
	}
	return scheme + "://" + host
}

func (s *Server) originAllowed(origin string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return false
	}
	for _, allowed := range s.Cfg.CORSOrigins {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(allowed), "/"), origin) {
			return true
		}
	}
	return false
}

func setCookie(c *gin.Context, name, value string, maxAge int, httpOnly bool, sameSite http.SameSite, secure bool) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: httpOnly, Secure: secure, SameSite: sameSite,
	})
}

// writeOAuthCSRF mints the double-submit token for the consent form.
// hub_csrf is SameSite=Strict, so a cross-site OAuth redirect does not send
// it and the form cannot copy it. This cookie is set on the consent response
// and comes back on the same-site Approve/Deny POST. A cross-site POST from
// another site does not include a Lax cookie.
func (s *Server) writeOAuthCSRF(c *gin.Context, token string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: cookieOAuthCSRF, Value: token, Path: "/oauth/authorize", MaxAge: 600,
		HttpOnly: true, Secure: cookieSecure(c, s.Cfg.PublicURL), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearOAuthCSRF(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: cookieOAuthCSRF, Value: "", Path: "/oauth/authorize", MaxAge: -1,
		HttpOnly: true, Secure: cookieSecure(c, s.Cfg.PublicURL), SameSite: http.SameSiteLaxMode,
	})
}

// writeAccountCSRF mints the double-submit token for the public account form.
// Login and signup have no session yet, so hub_csrf cannot bind the POST.
// SameSite=Lax is stored on the page that rendered the form and is withheld
// from a cross-site POST, which stops login CSRF into an attacker account.
func (s *Server) writeAccountCSRF(c *gin.Context, token string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: cookieAccountCSRF, Value: token, Path: "/oauth/account", MaxAge: 600,
		HttpOnly: true, Secure: cookieSecure(c, s.Cfg.PublicURL), SameSite: http.SameSiteLaxMode,
	})
}

func accountCSRFValid(c *gin.Context) bool {
	formToken := strings.TrimSpace(c.PostForm("_csrf"))
	cookie, err := c.Cookie(cookieAccountCSRF)
	if err != nil || formToken == "" || strings.TrimSpace(cookie) == "" || !constEq(formToken, cookie) {
		return false
	}
	return true
}

func (s *Server) writeSessionCookies(c *gin.Context, token, csrf string) {
	secure := cookieSecure(c, s.Cfg.PublicURL)
	maxAge := int(sessionIdle.Seconds())
	setCookie(c, cookieSession, token, maxAge, true, http.SameSiteLaxMode, secure)
	setCookie(c, cookieCSRF, csrf, maxAge, true, http.SameSiteStrictMode, secure)
	c.Header("X-CSRF", csrf)
}

func (s *Server) clearSessionCookies(c *gin.Context) {
	secure := cookieSecure(c, s.Cfg.PublicURL)
	setCookie(c, cookieSession, "", -1, true, http.SameSiteLaxMode, secure)
	setCookie(c, cookieCSRF, "", -1, true, http.SameSiteStrictMode, secure)
}

func sessionIdleExpired(lastSeen string) bool {
	if strings.TrimSpace(lastSeen) == "" {
		return false
	}
	seen, err := time.Parse(time.RFC3339, lastSeen)
	if err != nil {
		return false
	}
	return time.Since(seen) > sessionIdle
}

func scrubPublic(msg string) string {
	lower := strings.ToLower(msg)
	if strings.Contains(msg, "SQLSTATE") || strings.Contains(lower, "postgres") || strings.Contains(lower, "pgx") || strings.Contains(lower, "prepared statement") {
		return "request failed"
	}
	return msg
}

func wantsHTML(c *gin.Context) bool {
	accept := strings.ToLower(c.GetHeader("Accept"))
	if strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html") {
		return false
	}
	return true
}

func methodNotAllowed(allow string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Allow", allow)
		c.JSON(http.StatusMethodNotAllowed, gin.H{"detail": "method not allowed"})
	}
}
