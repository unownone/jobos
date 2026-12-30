package httpapi

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/unownone/jobos/server/internal/telemetry"
)

func firebaseTestServer(t *testing.T, db store.Store, open bool, verify func(context.Context, string, string) (string, string, error)) *httptest.Server {
	t.Helper()
	telemetry.Init(telemetry.Options{Exporter: "none", ServiceName: "jobos-firebase-test"})
	srv := New(config.Config{FirebaseProjectID: "demo-project", FirebaseAPIKey: "key", OpenSignup: open}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	srv.verifyFirebase = verify
	return httptest.NewServer(srv.Router())
}

func firebasePost(t *testing.T, c *http.Client, base, body string) (int, string) {
	t.Helper()
	res := postJSON(t, c, base+"/api/auth/firebase", body, "")
	defer res.Body.Close()
	return res.StatusCode, readBody(res)
}

func TestFirebaseLoginDoesNotCreateOrMergeAccounts(t *testing.T) {
	db := store.NewMemory()
	legacy := testServerWithStore(t, db)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, legacy.URL+"/api/auth/signup", `{"username":"legacy-user","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("legacy signup %d %s", res.StatusCode, readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, legacy.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	access, _ := mcpOAuthSession(t, client, legacy.URL, csrf)
	acctBefore, userBefore, err := db.AccountByUsername(context.Background(), "legacy-user")
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()

	ts := firebaseTestServer(t, db, true, func(_ context.Context, project, token string) (string, string, error) {
		if project != "demo-project" || token != "valid" {
			return "", "", errors.New("invalid token")
		}
		return "firebase-uid", "legacy@example.com", nil
	})
	defer ts.Close()
	status, _ := firebasePost(t, &http.Client{}, ts.URL, `{"idToken":"valid","action":"login"}`)
	if status != http.StatusConflict {
		t.Fatalf("unknown firebase login status %d", status)
	}
	if _, _, err := db.AccountByUsername(context.Background(), "legacy-user"); err != nil {
		t.Fatal("legacy account lost:", err)
	}
	acctAfter, userAfter, err := db.AccountByUsername(context.Background(), "legacy-user")
	if err != nil || acctBefore.ID != acctAfter.ID || userBefore.ID != userAfter.ID {
		t.Fatalf("legacy identity changed: before %s/%s after %s/%s err=%v", acctBefore.ID, userBefore.ID, acctAfter.ID, userAfter.ID, err)
	}
	if _, _, err := db.FirebaseUser(context.Background(), "demo-project:firebase-uid"); err == nil {
		t.Fatal("login auto-created or merged Firebase identity")
	}
	for _, route := range []string{"signup", "bootstrap", "login"} {
		res := postJSON(t, client, ts.URL+"/api/auth/"+route, "{}", "")
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatalf("%s status %d", route, res.StatusCode)
		}
	}
	// MCP transport sessions are process-local. Reconnect using the original OAuth grant.
	init := mcpCall(t, ts.URL, access, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"Migration"}}}`)
	session := init.Header.Get("Mcp-Session-Id")
	init.Body.Close()
	if session == "" {
		t.Fatal("existing OAuth grant failed after restart")
	}
	mcpToolText(t, ts.URL, access, session, 32, "identify", `{"name":"Migration tester"}`)
	before := mcpToolText(t, ts.URL, access, session, 33, "get_started", "{}")
	if !strings.Contains(before, "/login") {
		t.Fatalf("missing prompt %s", before)
	}
	for _, tc := range []struct {
		action, password string
		status           int
	}{
		{"link", "incorrect", 401}, {"link", "long-enough", 200}, {"login", "", 200}, {"link", "long-enough", 409},
	} {
		status, result := firebasePost(t, client, ts.URL, `{"idToken":"valid","action":"`+tc.action+`","username":"legacy-user","password":"`+tc.password+`"}`)
		if status != tc.status || status == 200 && (!strings.Contains(result, userBefore.ID) || !strings.Contains(result, acctBefore.ID)) {
			t.Fatalf("%s %d %s", tc.action, status, result)
		}
	}
	after := mcpToolText(t, ts.URL, access, session, 34, "get_started", "{}")
	if strings.Contains(after, "/login") || !strings.Contains(after, "lane_checks") {
		t.Fatalf("unexpected linked response %s", after)
	}

}

func TestFirebaseCreateAndLogin(t *testing.T) {
	db := store.NewMemory()
	ts := firebaseTestServer(t, db, true, func(_ context.Context, _, token string) (string, string, error) {
		if token == "bad" {
			return "", "", errors.New("bad token")
		}
		return "uid", "user@example.com", nil
	})
	defer ts.Close()
	status, _ := firebasePost(t, &http.Client{}, ts.URL, `{"idToken":"bad","action":"create","username":"user","password":"long-enough"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("invalid token status %d", status)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	for _, tc := range []struct {
		action string
		status int
	}{{"create", 200}, {"login", 200}, {"create", 409}} {
		status, result := firebasePost(t, client, ts.URL, `{"idToken":"ok","action":"`+tc.action+`","username":"user"}`)
		if status != tc.status {
			t.Fatalf("%s %d %s", tc.action, status, result)
		}
	}
	me, err := client.Get(ts.URL + "/api/auth/me")
	if err != nil {
		t.Fatal(err)
	}
	defer me.Body.Close()
	body := readBody(me)
	if me.StatusCode != http.StatusOK || !strings.Contains(body, `"firebaseUid":"uid"`) || strings.Contains(body, "demo-project:uid") {
		t.Fatalf("session firebase uid %d %s", me.StatusCode, body)
	}
}

func TestRawFirebaseUIDStripsProjectPrefix(t *testing.T) {
	if got := rawFirebaseUID("jobos-509314:abc", "jobos-509314"); got != "abc" {
		t.Fatalf("prefixed uid %q", got)
	}
	if got := rawFirebaseUID("abc", "jobos-509314"); got != "abc" {
		t.Fatalf("raw uid %q", got)
	}
	if got := rawFirebaseUID("  ", "jobos-509314"); got != "" {
		t.Fatalf("empty uid %q", got)
	}
}

func TestFirebaseGeneratedHandleAndClosedRegistration(t *testing.T) {
	db := store.NewMemory()
	ts := firebaseTestServer(t, db, false, func(_ context.Context, _, token string) (string, string, error) {
		return token, token + "@example.org", nil
	})
	defer ts.Close()
	signupOpen := func() bool {
		res, err := http.Get(ts.URL + "/api/auth/firebase")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var cfg struct{ SignupOpen bool }
		if err := json.NewDecoder(res.Body).Decode(&cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.SignupOpen
	}
	if !signupOpen() {
		t.Fatal("first signup unavailable")
	}
	res := postJSON(t, ts.Client(), ts.URL+"/api/auth/firebase", `{"idToken":"first","action":"create"}`, "stale")
	defer res.Body.Close()
	var payload struct {
		CSRF    string
		Account store.Account
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || !strings.HasPrefix(payload.Account.Username, "user-") || payload.CSRF == "" || payload.CSRF != res.Header.Get("X-CSRF") || payload.CSRF == "stale" {
		t.Fatal("expected a generated handle and fresh CSRF token")
	}
	if signupOpen() {
		t.Fatal("signup should be closed")
	}
	status, _ := firebasePost(t, ts.Client(), ts.URL, `{"idToken":"second","action":"create"}`)
	if status != 403 {
		t.Fatalf("unexpected signup status %d", status)
	}
}

func TestFirebaseDefaultOpenSignupAllowsNewUsers(t *testing.T) {
	t.Setenv("FIREBASE_PROJECT_ID", "demo-project")
	t.Setenv("FIREBASE_API_KEY", "key")
	t.Setenv("OPEN_SIGNUP", "")

	db := store.NewMemory()
	telemetry.Init(telemetry.Options{Exporter: "none", ServiceName: "jobos-firebase-test"})
	srv := New(config.Load(), db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	srv.verifyFirebase = func(_ context.Context, _, token string) (string, string, error) {
		return token, token + "@example.org", nil
	}
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	signupOpen := func() bool {
		res, err := http.Get(ts.URL + "/api/auth/firebase")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var cfg struct{ SignupOpen bool }
		if err := json.NewDecoder(res.Body).Decode(&cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.SignupOpen
	}

	if status, body := firebasePost(t, ts.Client(), ts.URL, `{"idToken":"first","action":"create"}`); status != http.StatusOK {
		t.Fatalf("first create %d %s", status, body)
	}
	if !signupOpen() {
		t.Fatal("expected signupOpen true by default when Firebase Auth is configured")
	}
	if status, body := firebasePost(t, ts.Client(), ts.URL, `{"idToken":"second","action":"create"}`); status != http.StatusOK {
		t.Fatalf("second create %d %s", status, body)
	}
}
