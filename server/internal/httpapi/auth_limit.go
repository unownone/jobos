package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/store"
)

const authFailLimit = 5

type authBucket struct {
	fails       int
	windowStart time.Time
	lockedUntil time.Time
}

// noteAuthFailure records a failed login, signup, or token attempt.
// After 5 failures in a minute the key is locked, then the lock grows.
func (s *Server) noteAuthFailure(c *gin.Context, action, ident string) (locked bool) {
	key := authKey(c, action, ident)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.authFails == nil {
		s.authFails = map[string]*authBucket{}
	}
	b := s.authFails[key]
	tick := time.Now()
	if b == nil || tick.Sub(b.windowStart) > time.Minute {
		b = &authBucket{windowStart: tick}
	}
	b.fails++
	if b.fails >= authFailLimit {
		shift := b.fails - authFailLimit
		if shift > 4 {
			shift = 4
		}
		b.lockedUntil = tick.Add(time.Minute << shift)
		locked = true
	}
	s.authFails[key] = b
	if locked {
		_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{
			TS: now(), Actor: strings.TrimSpace(ident), ActorRole: "auth", Action: "auth_rate_limited",
		})
	}
	return locked
}

func (s *Server) authLocked(c *gin.Context, action, ident string) bool {
	key := authKey(c, action, ident)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	b := s.authFails[key]
	if b == nil {
		return false
	}
	return time.Now().Before(b.lockedUntil)
}

func (s *Server) clearAuthFailures(c *gin.Context, action, ident string) {
	key := authKey(c, action, ident)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	delete(s.authFails, key)
}

func authKey(c *gin.Context, action, ident string) string {
	ip := ""
	if c != nil {
		ip = c.ClientIP()
	}
	return ip + "\n" + action + "\n" + strings.ToLower(strings.TrimSpace(ident))
}

func failAuthLimited(c *gin.Context) {
	c.Header("Retry-After", "60")
	fail(c, http.StatusTooManyRequests, "too many attempts")
}
