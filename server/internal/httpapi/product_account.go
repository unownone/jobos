package httpapi

import (
	"crypto/subtle"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

const (
	recoveryPrefix = "jhrec_"
	uploadPrefix   = "upl_"
	uploadTTL      = 15 * time.Minute
)

func recoveryKey(accountID string) string { return "recovery:" + accountID }

func uploadKey(token string) string { return "resume_upload:" + token }

func (s *Server) recoveryHash(c *gin.Context, accountID string) string {
	raw, err := s.DB.GetKV(c.Request.Context(), recoveryKey(accountID))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(raw)
}

func (s *Server) storeRecovery(c *gin.Context, accountID, code string) {
	_ = s.DB.PutKV(c.Request.Context(), recoveryKey(accountID), hash(code), now())
}

func recoveryMatches(stored, code string) bool {
	if stored == "" || code == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(stored), []byte(hash(code))) == 1
}

func newRecoveryCode() string { return recoveryPrefix + random(16) }

func (s *Server) mintRecovery(c *gin.Context, accountID string) string {
	code := newRecoveryCode()
	s.storeRecovery(c, accountID, code)
	return code
}

// ensureProfileEmail copies an email identifier into the profile when that field is empty.
func (s *Server) ensureProfileEmail(c *gin.Context, accountID, email string) {
	email = strings.TrimSpace(email)
	if email == "" || !strings.Contains(email, "@") {
		return
	}
	existing := s.profileText(c, accountID)
	_, current, _, _ := parseProfile(existing)
	if current != "" {
		return
	}
	_ = s.writeProfile(c, accountID, mergeFlatYAML(existing, map[string]string{"email": email}))
}

func (s *Server) oauthAccountPage(c *gin.Context) {
	next := safeOAuthNext(c.Query("next"))
	if _, err := s.authenticate(c); err == nil {
		csrf, _ := c.Cookie(cookieCSRF)
		c.Data(http.StatusOK, "text/html; charset=utf-8", rotatePage(next, csrf))
		return
	}
	s.renderAccount(c, http.StatusOK, next, "")
}

func (s *Server) oauthAccount(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		s.renderAccount(c, http.StatusBadRequest, "", "Could not read the form.")
		return
	}
	next := safeOAuthNext(c.PostForm("next"))
	action := strings.TrimSpace(c.PostForm("action"))
	if action == "rotate" {
		// The rotate form belongs to a logged-in session. It posts hub_csrf,
		// which a browser form cannot send as the X-CSRF header.
		if c.GetHeader("X-CSRF") == "" {
			if token := strings.TrimSpace(c.PostForm("_csrf")); token != "" {
				c.Request.Header.Set("X-CSRF", token)
			}
		}
		s.rotateRecovery(c, next)
		return
	}
	if !accountCSRFValid(c) {
		s.renderAccount(c, http.StatusForbidden, next, "Reload the page and submit the form again.")
		return
	}
	identifier := strings.TrimSpace(c.PostForm("identifier"))
	if identifier == "" {
		identifier = strings.TrimSpace(c.PostForm("username"))
	}
	password := c.PostForm("password")
	recovery := strings.TrimSpace(c.PostForm("recovery_code"))
	if identifier == "" {
		s.renderAccount(c, http.StatusBadRequest, next, "Enter the email or username for this account.")
		return
	}
	ident := normalizeLogin(identifier)
	if s.authLocked(c, "login", ident) {
		c.Header("Retry-After", "60")
		s.renderAccount(c, http.StatusTooManyRequests, next, "Too many attempts. Wait and try again.")
		return
	}
	if recovery != "" && password == "" {
		s.loginWithRecovery(c, ident, recovery, next)
		return
	}
	if password == "" {
		s.renderAccount(c, http.StatusBadRequest, next, "Enter the password for this account, or a recovery code.")
		return
	}
	if msg := passwordProblem(password); msg != "" && !s.accountExists(c, ident) {
		s.renderAccount(c, http.StatusUnprocessableEntity, next, msg)
		return
	}
	if s.accountExists(c, ident) {
		s.loginWithPassword(c, ident, password, next)
		return
	}
	s.createFromOAuth(c, ident, password, next)
}

func (s *Server) accountExists(c *gin.Context, ident string) bool {
	if _, _, _, err := s.credentialsForLogin(c.Request.Context(), ident); err == nil {
		return true
	}
	return false
}

func (s *Server) loginWithPassword(c *gin.Context, ident, password, next string) {
	acc, user, pwHash, err := s.credentialsForLogin(c.Request.Context(), ident)
	if err != nil || user.DisabledAt != "" || !checkPassword(pwHash, password) {
		if s.noteAuthFailure(c, "login", ident) {
			c.Header("Retry-After", "60")
			s.renderAccount(c, http.StatusTooManyRequests, next, "Too many attempts. Wait and try again.")
			return
		}
		s.renderAccount(c, http.StatusUnauthorized, next, "That identifier and password did not match.")
		return
	}
	s.clearAuthFailures(c, "login", ident)
	csrf := s.setSession(c, user)
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: acc.ID, TS: now(), ActorRole: "admin", Actor: actorName(user), Action: "login"})
	if s.recoveryHash(c, acc.ID) == "" {
		code := s.mintRecovery(c, acc.ID)
		c.Data(http.StatusOK, "text/html; charset=utf-8", recoveryPage(code, next, csrf))
		return
	}
	if next == "" {
		next = "/oauth/authorize"
	}
	c.Redirect(http.StatusFound, next)
}

func (s *Server) loginWithRecovery(c *gin.Context, ident, code, next string) {
	acc, user, _, err := s.credentialsForLogin(c.Request.Context(), ident)
	stored := ""
	if err == nil {
		stored = s.recoveryHash(c, acc.ID)
	}
	if err != nil || user.DisabledAt != "" || !recoveryMatches(stored, code) {
		if s.noteAuthFailure(c, "login", ident) {
			c.Header("Retry-After", "60")
			s.renderAccount(c, http.StatusTooManyRequests, next, "Too many attempts. Wait and try again.")
			return
		}
		s.renderAccount(c, http.StatusUnauthorized, next, "That recovery code did not match.")
		return
	}
	s.clearAuthFailures(c, "login", ident)
	s.setSession(c, user)
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: acc.ID, TS: now(), ActorRole: "admin", Actor: actorName(user), Action: "login"})
	if next == "" {
		next = "/oauth/authorize"
	}
	c.Redirect(http.StatusFound, next)
}

func (s *Server) createFromOAuth(c *gin.Context, ident, password, next string) {
	if !s.signupOpen(c) {
		s.noteAuthFailure(c, "signup", ident)
		s.renderAccount(c, http.StatusForbidden, next, "Signup is closed.")
		return
	}
	email := ""
	username := ident
	if strings.Contains(ident, "@") {
		email = ident
		username = usernameFromEmail(c, s, email)
	} else {
		var msg string
		username, msg = normalizeUsername(ident)
		if msg != "" {
			s.renderAccount(c, http.StatusUnprocessableEntity, next, msg)
			return
		}
	}
	if _, _, err := s.DB.AccountByUsername(c.Request.Context(), username); err == nil {
		s.renderAccount(c, http.StatusConflict, next, "That account already exists. Log in.")
		return
	}
	pw, err := hashPassword(password)
	if err != nil {
		s.renderAccount(c, http.StatusInternalServerError, next, "Could not store the password.")
		return
	}
	acc := store.Account{ID: newID("acc_"), Username: username, PasswordHash: pw, CreatedAt: now()}
	user := store.User{
		ID: newID("usr_"), AccountID: acc.ID, Kind: "admin", Email: email,
		DisplayName: username, PasswordHash: pw, Metadata: []byte("{}"), CreatedAt: now(),
	}
	if err := s.DB.CreateAccount(c.Request.Context(), acc, user); err != nil {
		s.renderAccount(c, http.StatusConflict, next, "That account already exists. Log in.")
		return
	}
	if email != "" {
		s.ensureProfileEmail(c, acc.ID, email)
	}
	csrf := s.setSession(c, user)
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{AccountID: acc.ID, TS: now(), ActorRole: "admin", Actor: username, Action: "signup"})
	code := s.mintRecovery(c, acc.ID)
	c.Data(http.StatusOK, "text/html; charset=utf-8", recoveryPage(code, next, csrf))
}

func usernameFromEmail(c *gin.Context, s *Server, email string) string {
	local := strings.Split(email, "@")[0]
	name, msg := normalizeUsername(local)
	if msg != "" {
		name = "user" + random(3)
	}
	if _, _, err := s.DB.AccountByUsername(c.Request.Context(), name); err == nil {
		name = name + random(2)
		if len(name) > 64 {
			name = name[:64]
		}
	}
	return name
}

func (s *Server) rotateRecovery(c *gin.Context, next string) {
	p, err := s.authenticate(c)
	if err != nil || p.AccountID == "" {
		s.renderAccount(c, http.StatusUnauthorized, next, "Log in before rotating the recovery code.")
		return
	}
	code := s.mintRecovery(c, p.AccountID)
	csrf, _ := c.Cookie(cookieCSRF)
	c.Data(http.StatusOK, "text/html; charset=utf-8", recoveryPage(code, next, csrf))
}

func safeOAuthNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" {
		return ""
	}
	if !strings.HasPrefix(next, "/oauth/") || strings.HasPrefix(next, "//") || strings.Contains(next, "://") {
		return ""
	}
	return next
}

func actorName(user store.User) string {
	if user.DisplayName != "" {
		return user.DisplayName
	}
	if user.Email != "" {
		return user.Email
	}
	return user.ID
}

func (s *Server) renderAccount(c *gin.Context, status int, next, errMsg string) {
	token := random(18)
	s.writeAccountCSRF(c, token)
	c.Data(status, "text/html; charset=utf-8", accountPage(next, token, errMsg))
}

func accountPage(next, csrf, errMsg string) []byte {
	errHTML := ""
	if errMsg != "" {
		errHTML = "<p class=\"error\">" + htmlEscape(errMsg) + "</p>"
	}
	page := "<!doctype html><title>jobOS account</title><h1>Create an account or log in</h1>" +
		"<p>One login identifier has one account. The password is typed on this page only.</p>" +
		errHTML +
		"<form method=\"post\" action=\"/oauth/account\">" +
		"<input type=\"hidden\" name=\"_csrf\" value=\"" + htmlEscape(csrf) + "\">" +
		"<input type=\"hidden\" name=\"next\" value=\"" + htmlEscape(next) + "\">" +
		"<p><label>Email or username<br><input name=\"identifier\" autocomplete=\"username\" required></label></p>" +
		"<p><label>Password<br><input name=\"password\" type=\"password\" autocomplete=\"current-password\"></label></p>" +
		"<p><label>Recovery code<br><input name=\"recovery_code\" autocomplete=\"off\"></label></p>" +
		"<button type=\"submit\">Continue</button></form>"
	return []byte(page)
}

func rotatePage(next, csrf string) []byte {
	if next == "" {
		next = "/connect"
	}
	page := "<!doctype html><title>Recovery code</title><h1>Rotate the recovery code</h1>" +
		"<p>Rotating shows a new code once. The previous code stops working.</p>" +
		rotateForm(next, csrf) +
		"</form>"
	return []byte(page)
}

func recoveryPage(code, next, csrf string) []byte {
	if next == "" {
		next = "/connect"
	}
	page := "<!doctype html><title>Recovery code</title><h1>Save this recovery code</h1>" +
		"<p>This code is shown once. It stays valid until you rotate it on this page. Using it does not use it up.</p>" +
		"<p id=\"recovery-code\"><code>" + htmlEscape(code) + "</code></p>" +
		"<p><a href=\"" + htmlEscape(next) + "\">Continue</a></p>" +
		rotateForm(next, csrf) +
		"</form>"
	return []byte(page)
}

func rotateForm(next, csrf string) string {
	return "<form method=\"post\" action=\"/oauth/account\">" +
		"<input type=\"hidden\" name=\"action\" value=\"rotate\">" +
		"<input type=\"hidden\" name=\"_csrf\" value=\"" + htmlEscape(csrf) + "\">" +
		"<input type=\"hidden\" name=\"next\" value=\"" + htmlEscape(next) + "\">" +
		"<button type=\"submit\">Rotate recovery code</button>"
}

func (s *Server) mintResumeUpload(c *gin.Context, accountID string) string {
	token := uploadPrefix + random(16)
	exp := time.Now().UTC().Add(uploadTTL).Format(time.RFC3339)
	_ = s.DB.PutKV(c.Request.Context(), uploadKey(token), accountID+"|"+exp, now())
	return strings.TrimRight(s.publicURL(c), "/") + "/api/resume/upload/" + token
}

func (s *Server) resumeUpload(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	raw, err := s.DB.GetKV(c.Request.Context(), uploadKey(token))
	if err != nil || !strings.Contains(raw, "|") {
		fail(c, 404, "upload link not found")
		return
	}
	accountID, exp, _ := strings.Cut(raw, "|")
	if accountID == "" || exp < now() {
		fail(c, 410, "upload link expired")
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 8<<20+1))
	if err != nil {
		fail(c, 422, "resume bytes are required")
		return
	}
	if msg := resumePDF(body); msg != "" {
		fail(c, 422, msg)
		return
	}
	if err := s.Blobs.Put(c.Request.Context(), accountID, resumeKey, body, "application/pdf", resumeKey); err != nil {
		fail(c, 500, "could not store the resume")
		return
	}
	_ = s.DB.PutKV(c.Request.Context(), uploadKey(token), "", now())
	c.JSON(http.StatusOK, gin.H{"ok": true, "bytes": len(body)})
}
