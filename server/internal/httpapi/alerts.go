package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

const digestInterval = 3 * time.Hour

type listingNotice struct {
	ID        string `json:"id"`
	Company   string `json:"company"`
	Title     string `json:"title"`
	ExpiresAt string `json:"expires_at"`
	Source    string `json:"expiry_source"`
}
type expiryDigest struct {
	Expiring []listingNotice `json:"expiring"`
	Expired  []listingNotice `json:"expired"`
}

func (s *Server) digest(ctx context.Context, account string, at time.Time) (expiryDigest, error) {
	d := expiryDigest{[]listingNotice{}, []listingNotice{}}
	paused := false
	jobs, _, _, err := s.DB.ListJobs(ctx, store.JobFilter{AccountID: account, View: "card", Sort: "expires_at", Dir: "asc", Stopped: &paused, ExpiryAfter: at.Add(-digestInterval).Format(time.RFC3339), ExpiryUntil: at.Add(digestInterval).Format(time.RFC3339)})
	if err != nil {
		return d, err
	}
	for _, j := range jobs {
		if !j.PendingListing() && j.Status != "expired" {
			continue
		}
		n := listingNotice{j.ID, j.Company, j.Title, j.ExpiresAt, j.ExpirySource}
		if j.Unavailable(at.Format(time.RFC3339)) {
			d.Expired = append(d.Expired, n)
		} else {
			d.Expiring = append(d.Expiring, n)
		}
	}
	return d, nil
}

func (s *Server) expiryDigest(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	p := principalFrom(c)
	if c.Query("push") == "1" {
		endpoint, err := s.DB.AlertEndpoint(c.Request.Context(), p.SessionID)
		if err != nil || endpoint == "" {
			fail(c, 403, "alerts disabled")
			return
		}
	}
	d, err := s.digest(c.Request.Context(), p.AccountID, time.Now().UTC())
	if err != nil {
		fail(c, 500, "could not read expiry digest")
		return
	}
	c.JSON(200, d)
}

// Only browser push services may receive requests. Never follow redirects.
func pushOrigin(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 2048 || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(u.Path) < 2 || strings.Contains(u.Path, "..") {
		return ""
	}
	switch u.Host {
	case "fcm.googleapis.com":
		if !strings.HasPrefix(u.Path, "/fcm/send/") && !strings.HasPrefix(u.Path, "/wp/") {
			return ""
		}
	case "updates.push.services.mozilla.com":
		if !strings.HasPrefix(u.Path, "/wpush/") {
			return ""
		}
	case "web.push.apple.com":
	default:
		return ""
	}
	return "https://" + u.Host
}
func (s *Server) vapidKey(ctx context.Context) (*ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	raw, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	raw, err = s.DB.PushKey(ctx, raw)
	if err != nil {
		return nil, err
	}
	return x509.ParseECPrivateKey(raw)
}
func publicPushKey(key *ecdsa.PrivateKey) string {
	return base64.RawURLEncoding.EncodeToString(elliptic.Marshal(key.Curve, key.X, key.Y))
}
func (s *Server) expiryAlerts(c *gin.Context) {
	p := principalFrom(c)
	if p.Auth != "session" || p.SessionID == "" {
		fail(c, 403, "browser sign-in required")
		return
	}
	ctx := c.Request.Context()
	c.Header("Cache-Control", "no-store")
	if c.Request.Method == "GET" {
		key, err := s.vapidKey(ctx)
		if err != nil {
			fail(c, 500, "push key unavailable")
			return
		}
		endpoint, err := s.DB.AlertEndpoint(ctx, p.SessionID)
		if err != nil {
			fail(c, 500, "notification settings unavailable")
			return
		}
		c.JSON(200, gin.H{"enabled": endpoint != "", "public_key": publicPushKey(key)})
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if c.Request.Method == "PUT" && (c.ShouldBindJSON(&body) != nil || pushOrigin(body.Endpoint) == "") {
		fail(c, 422, "unsupported browser push endpoint")
		return
	}
	if err := s.DB.SetAlert(ctx, p.SessionID, body.Endpoint); err != nil {
		fail(c, 409, "unable to register this browser subscription")
		return
	}
	c.JSON(200, gin.H{"enabled": body.Endpoint != ""})
}

// RFC 8292. A payload-free push wakes the worker. Job information only
// travels over the authenticated same-origin API, never to the push service.
func pushRequest(ctx context.Context, key *ecdsa.PrivateKey, endpoint, subject string, at time.Time) (*http.Request, error) {
	origin := pushOrigin(endpoint)
	if origin == "" {
		return nil, errors.New("unsupported push endpoint")
	}
	enc := base64.RawURLEncoding.EncodeToString
	claims, err := json.Marshal(gin.H{"aud": origin, "sub": subject, "exp": at.Add(time.Hour).Unix()})
	if err != nil {
		return nil, err
	}
	token := enc([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc(claims)
	h := sha256.Sum256([]byte(token))
	r, s, err := ecdsa.Sign(rand.Reader, key, h[:])
	if err != nil {
		return nil, err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "vapid t="+token+"."+enc(signature)+", k="+publicPushKey(key))
	req.Header.Set("TTL", "600")
	req.Header.Set("Topic", "jobos-expiry")
	return req, nil
}

func (s *Server) SendAlerts(ctx context.Context, at time.Time, client *http.Client) error {
	at = at.UTC()
	due, err := s.DB.ClaimAlerts(ctx, at, sessionIdle)
	if err != nil || len(due) == 0 {
		return err
	}
	key, err := s.vapidKey(ctx)
	if err != nil {
		return err
	}
	subject := s.Cfg.PublicURL
	if !strings.HasPrefix(subject, "https://") {
		subject = "https://localhost"
	}
	digests := map[string]expiryDigest{}
	var result error
	for _, a := range due {
		d, ok := digests[a.AccountID]
		if !ok {
			d, err = s.digest(ctx, a.AccountID, at)
			if err != nil {
				result = err
				continue
			}
			digests[a.AccountID] = d
		}
		next := at.Add(digestInterval).Format(time.RFC3339)
		if len(d.Expiring)+len(d.Expired) == 0 {
			// Empty checks do not consume the next three-hour notification window.
			next = at.Add(5 * time.Minute).Format(time.RFC3339)
		} else {
			req, e := pushRequest(ctx, key, a.Endpoint, subject, at)
			if e != nil {
				result = e
				continue
			}
			res, e := client.Do(req)
			if e != nil {
				result = errors.New("web push delivery failed")
				continue
			}
			res.Body.Close()
			switch {
			case res.StatusCode == 404 || res.StatusCode == 410:
				next = ""
			case res.StatusCode < 200 || res.StatusCode >= 300:
				result = errors.New("web push rejected: " + http.StatusText(res.StatusCode))
				next = at.Add(10 * time.Minute).Format(time.RFC3339)
			}
		}
		if e := s.DB.FinishAlert(ctx, a, next); e != nil {
			result = e
		}
	}
	return result
}

func (s *Server) RunAlerts(ctx context.Context, report func(error)) {
	client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := s.SendAlerts(ctx, time.Now(), client); err != nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
