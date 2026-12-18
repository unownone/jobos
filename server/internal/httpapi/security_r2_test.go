package httpapi

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
)

func TestR2CORSCookiesAndHeaders(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(res)
	if res.Header.Get("Access-Control-Allow-Origin") != "" || res.Header.Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("reflected cors %v", res.Header)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("headers %v", res.Header)
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("csp %s", res.Header.Get("Content-Security-Policy"))
	}
	if !strings.Contains(body, `"ok":true`) || strings.Contains(body, "ready_for_agents") {
		t.Fatalf("health %s", body)
	}

	pre, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/jobs/x", nil)
	pre.Header.Set("Origin", "https://evil.example")
	pre.Header.Set("Access-Control-Request-Method", "PATCH")
	res, err = http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("preflight %d %v", res.StatusCode, res.Header)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res = postJSON(t, client, ts.URL+"/api/auth/login", `{"username":"ada","password":"long-enough"}`, "")
	if res.StatusCode != 401 {
		t.Fatalf("login before signup %d", res.StatusCode)
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"Ada","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	cookies := res.Header.Values("Set-Cookie")
	res.Body.Close()
	joined := strings.Join(cookies, "\n")
	if !strings.Contains(joined, "hub_session=") || !strings.Contains(joined, "SameSite=Lax") || !strings.Contains(joined, "HttpOnly") {
		t.Fatalf("session cookie %s", joined)
	}
	if !strings.Contains(joined, "hub_csrf=") || !strings.Contains(joined, "SameSite=Strict") {
		t.Fatalf("csrf cookie %s", joined)
	}
	for _, line := range cookies {
		if strings.HasPrefix(line, "hub_csrf=") && !strings.Contains(line, "HttpOnly") {
			t.Fatalf("csrf not httponly %s", line)
		}
	}

	res = postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ADA","password":"another-pass-99"}`, "")
	if res.StatusCode != 409 {
		t.Fatalf("case signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"second","password":"another-pass-99"}`, "")
	if res.StatusCode != 403 {
		t.Fatalf("open signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"tiny","password":"abc"}`, "")
	if res.StatusCode != 422 || !strings.Contains(readBody(res), "Password must be at least 10 characters") {
		t.Fatalf("short password %s", readBody(res))
	}
	res = postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"commoner","password":"12345678"}`, "")
	common := readBody(res)
	if res.StatusCode != 422 || (!strings.Contains(common, "too common") && !strings.Contains(common, "at least 10")) {
		t.Fatalf("common %s", common)
	}
}

func TestR2LoginRateLimit(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ada","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	var last int
	for i := 0; i < 6; i++ {
		res = postJSON(t, client, ts.URL+"/api/auth/login", `{"username":"ada","password":"wrong-password"}`, "")
		last = res.StatusCode
		res.Body.Close()
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", last)
	}
}

func TestR2ResumeAndProfileAndConnect(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate/resume", "text/plain", "hello not a pdf", csrf)
	if res.StatusCode != 422 {
		t.Fatalf("resume %d %s", res.StatusCode, readBody(res))
	}
	bad := "name: Ada Lovelace\nemail: ada@lovelace.test\ntitles:\n  - Engineer\nlocations:\n  - Remote\nyears: abc\nlinkedin_url: javascript:alert(1)\n"
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", bad, csrf)
	body := readBody(res)
	if res.StatusCode != 422 || !strings.Contains(body, "years") || !strings.Contains(body, "https") {
		t.Fatalf("profile %d %s", res.StatusCode, body)
	}
	legacy := "name: Ada Lovelace\nemail: ada@lovelace.test\ntitles:\n  - Engineer\nlocations:\n  - Remote\n"
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", legacy, csrf)
	if res.StatusCode != 200 {
		t.Fatalf("legacy name %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	pub, err := http.Get(ts.URL + "/api/candidate/public?account_id=acc_anything")
	if err != nil {
		t.Fatal(err)
	}
	pubBody := readBody(pub)
	if strings.Contains(pubBody, `"source":"blob"`) || strings.Contains(pubBody, `"ready_for_agents":true`) {
		t.Fatalf("oracle %s", pubBody)
	}
	hop := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = hop.Get(ts.URL + "/connect")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.Contains(res.Header.Get("Location"), "/login?next=") {
		t.Fatalf("connect %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestCORSAllowsIfNoneMatchAndExposesETag(t *testing.T) {
	srv := New(config.Config{
		PublicURL:   "https://jobs.ikr.one",
		FrontendURL: "https://jobos.ikr.one",
		CORSOrigins: []string{"https://jobos.ikr.one"},
	}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	pre, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/jobs", nil)
	pre.Header.Set("Origin", "https://jobos.ikr.one")
	pre.Header.Set("Access-Control-Request-Method", "GET")
	pre.Header.Set("Access-Control-Request-Headers", "If-None-Match")
	res, err := http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status=%d", res.StatusCode)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "https://jobos.ikr.one" {
		t.Fatalf("allow-origin=%q", got)
	}
	if got := res.Header.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "If-None-Match") {
		t.Fatalf("allow-headers=%q missing If-None-Match", got)
	}
	if got := res.Header.Get("Access-Control-Expose-Headers"); !strings.Contains(got, "ETag") {
		t.Fatalf("expose-headers=%q missing ETag", got)
	}
}
