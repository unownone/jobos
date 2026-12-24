package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

var projectName = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$")

// rawFirebaseUID strips the stored "<projectId>:" prefix used by jobOS auth.
// Analytics must identify people by the raw Firebase UID shared with Resume AI.
func rawFirebaseUID(stored, projectID string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	if projectID != "" {
		if uid, ok := strings.CutPrefix(stored, projectID+":"); ok {
			return strings.TrimSpace(uid)
		}
	}
	return stored
}

// Partial configuration fails closed, never falling back to password access.
func (s *Server) firebaseConfigured() bool {
	return s.Cfg.FirebaseProjectID != "" || s.Cfg.FirebaseAPIKey != ""
}
func (s *Server) firebaseEnabled() bool {
	return projectName.MatchString(s.Cfg.FirebaseProjectID) && s.Cfg.FirebaseAPIKey != ""
}
func (s *Server) firebaseConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !s.firebaseEnabled() {
		if s.firebaseConfigured() {
			fail(c, 503, "Incomplete Firebase configuration")
			return
		}
		c.JSON(200, gin.H{"enabled": false})
		return
	}
	signupOpen := s.Cfg.OpenSignup
	if !signupOpen {
		_, lookup := s.DB.FirstAdmin(c.Request.Context())
		signupOpen = errors.Is(lookup, store.ErrNotFound)
	}
	c.JSON(200, gin.H{"enabled": true, "signupOpen": signupOpen, "boardSync": s.Cfg.FirestoreBoardSync && s.DB.Name() == "postgres", "projectId": s.Cfg.FirebaseProjectID, "apiKey": s.Cfg.FirebaseAPIKey, "authDomain": s.Cfg.FirebaseProjectID + ".firebaseapp.com"})
}

func (s *Server) firebaseAuth(c *gin.Context) {
	if !s.firebaseEnabled() {
		fail(c, 503, "Google sign-in unavailable")
		return
	}
	// A cross-origin form must never be able to initiate a login or link.
	if c.ContentType() != "application/json" {
		fail(c, 415, "JSON required")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32768)
	var body struct {
		IDToken                    string `json:"idToken"`
		Action, Username, Password string
	}
	if c.ShouldBindJSON(&body) != nil || body.IDToken == "" {
		fail(c, 400, "Firebase ID token required")
		return
	}
	ctx := c.Request.Context()
	uid, email, err := s.verifyFirebase(ctx, s.Cfg.FirebaseProjectID, body.IDToken)
	if err != nil || uid == "" || email == "" {
		fail(c, 401, "Sign in again with a verified Google account")
		return
	}
	uid = s.Cfg.FirebaseProjectID + ":" + uid
	email = strings.ToLower(strings.TrimSpace(email))
	var a store.Account
	var u store.User
	switch body.Action {
	case "login":
		a, u, err = s.DB.FirebaseUser(ctx, uid)
		if errors.Is(err, store.ErrNotFound) {
			fail(c, 409, "Choose whether to link or create an account")
			return
		}
		if err == nil && (u.DisabledAt != "" || !strings.EqualFold(u.Email, email)) {
			fail(c, 403, "Account disabled or verified email changed")
			return
		}
	case "link":
		ident := normalizeLogin(body.Username)
		if ident == "" || body.Password == "" {
			fail(c, 401, "Check your jobOS username and password and try again.")
			return
		}
		if s.authLocked(c, "login", ident) {
			failAuthLimited(c)
			return
		}
		var pw string
		a, u, pw, err = s.credentialsForLogin(ctx, ident)
		if err != nil || u.DisabledAt != "" || u.Kind != "admin" || pw == "" || !checkPassword(pw, body.Password) {
			if s.noteAuthFailure(c, "login", ident) {
				failAuthLimited(c)
				return
			}
			fail(c, 401, "Check your jobOS username and password and try again.")
			return
		}
		s.clearAuthFailures(c, "login", ident)
		err = s.DB.LinkFirebase(ctx, u.ID, uid, email)
		u.Email = email
	case "create":
		// Keep explicit usernames for existing API clients. Do not derive
		// public account handles from private email addresses.
		if body.Username == "" {
			body.Username = "user-" + random(8)
		}
		name, msg := normalizeUsername(body.Username)
		if msg != "" {
			fail(c, 422, msg)
			return
		}
		a = store.Account{ID: newID("acc_"), Username: name, CreatedAt: now()}
		u = store.User{ID: newID("usr_"), AccountID: a.ID, Kind: "admin", DisplayName: name, Email: email, Metadata: []byte("{}"), CreatedAt: now()}
		err = s.DB.CreateFirebaseAccount(ctx, a, u, uid, s.Cfg.OpenSignup)
		if errors.Is(err, store.ErrSignupClosed) {
			fail(c, 403, "signup is closed")
			return
		}
	default:
		fail(c, 400, "Unknown sign-in action")
		return
	}
	if errors.Is(err, store.ErrConflict) {
		fail(c, 409, "This account is already connected. Sign in with the Google account you used before.")
		return
	}
	if err != nil {
		fail(c, 500, "Unable to access account")
		return
	}
	if err := s.setSession(c, u); err != nil {
		fail(c, 500, "Please sign in again with Google")
		return
	}
	_, _ = s.DB.AddEvent(ctx, store.Event{AccountID: a.ID, TS: now(), ActorRole: u.Kind, Actor: a.Username, Action: "firebase_" + body.Action})
	c.JSON(200, gin.H{"ok": true, "csrf": c.Writer.Header().Get("X-CSRF"), "user": publicUser(u), "account": gin.H{"id": a.ID, "username": a.Username}})
}
