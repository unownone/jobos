package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
	"github.com/unownone/jobos/server/internal/telemetry"
)

func TestChatGPTRegistration(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	const (
		cgptStable   = "https://chatgpt.com/connector_platform_oauth_redirect"
		cgptScoped   = "https://chatgpt.com/connector/oauth/abc-123_xyz"
		openaiApps   = "https://platform.openai.com/apps-manage/oauth"
		codexNative  = "codex://connector/oauth_callback"
		claudeAI     = "https://claude.ai/api/mcp/auth_callback"
		claudeCom    = "https://claude.com/api/mcp/auth_callback"
		claudeSDK    = "claude://claude.ai/mcp-auth-callback/sdk"
		claudeConns  = "claude://claude.ai/settings/connectors"
		loopbackCB   = "http://127.0.0.1:9/cb"
		httpsOtherCB = "https://example.org/cb"
		nativeOther  = "cursor://anysphere.cursor-retrieval/oauth/callback"
	)
	for _, tc := range []struct {
		name      string
		redirects []string
		want      int
	}{
		// Official ChatGPT / OpenAI callbacks
		{"ChatGPT", []string{cgptStable}, 201},
		{"ChatGPT", []string{cgptScoped}, 201},
		{"ChatGPT", []string{openaiApps}, 201},
		{"ChatGPT", []string{codexNative}, 201},
		{"OpenAI", []string{cgptStable}, 201},
		{"OpenAI", []string{cgptScoped}, 201},
		{"OpenAI", []string{openaiApps}, 201},
		{"OpenAI", []string{codexNative}, 201},
		// Official Claude / Claude Desktop / Anthropic callbacks
		{"Claude", []string{claudeAI}, 201},
		{"Claude", []string{claudeCom}, 201},
		{"Claude", []string{claudeSDK}, 201},
		{"Claude", []string{claudeConns}, 201},
		{"Claude Desktop", []string{claudeAI}, 201},
		{"Claude Desktop", []string{claudeCom}, 201},
		{"Claude Desktop", []string{claudeSDK}, 201},
		{"Claude Desktop", []string{claudeConns}, 201},
		{"Anthropic", []string{claudeAI}, 201},
		{"Anthropic", []string{claudeCom}, 201},
		{"Anthropic", []string{claudeSDK}, 201},
		{"Anthropic", []string{claudeConns}, 201},
		// Non-reserved clients
		{"Cursor", []string{loopbackCB}, 201},
		{"Cursor", []string{nativeOther}, 201},
		{"Claude Code", []string{loopbackCB}, 201},
		{"Codex", []string{loopbackCB}, 201},
		{"Grok", []string{httpsOtherCB}, 201},
		{"Gemini", []string{httpsOtherCB}, 201},
		// Spoofing / mismatched / invalid callbacks
		{"ChatGPT", []string{cgptStable, httpsOtherCB}, 400},
		{"ChatGPT", []string{"https://chatgpt.com.example.org/connector/oauth/id"}, 400},
		{"ChatGPT", []string{loopbackCB}, 400},
		{"ChatGPT", []string{cgptScoped + "/extra"}, 400},
		{"ChatGPT", []string{cgptStable + "?next=x"}, 400},
		{"ChatGPT", []string{claudeAI}, 400},
		{"Claude", []string{cgptStable}, 400},
		{"Claude", []string{loopbackCB}, 400},
		{"Claude", []string{httpsOtherCB}, 400},
		{"Claude", []string{claudeAI + "/extra"}, 400},
		{"Claude", []string{claudeAI + "?next=x"}, 400},
		{"Claude (Official)", []string{claudeAI}, 400},
	} {
		body, err := json.Marshal(map[string]any{"client_name": tc.name, "redirect_uris": tc.redirects, "token_endpoint_auth_method": "client_secret_post"})
		if err != nil {
			t.Fatal(err)
		}
		res := postJSON(t, http.DefaultClient, ts.URL+"/oauth/register", string(body), "")
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("%s %v: got %d, want %d", tc.name, tc.redirects, res.StatusCode, tc.want)
		}
	}
}

func TestOAuthClientSecretBasicAndISS(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// Verify authorization server metadata advertises client_secret_basic and RFC 9207 iss support.
	metaRes, err := client.Get(ts.URL + "/.well-known/oauth-authorization-server")
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.NewDecoder(metaRes.Body).Decode(&meta); err != nil {
		t.Fatal(err)
	}
	metaRes.Body.Close()
	if meta["authorization_response_iss_parameter_supported"] != true {
		t.Fatalf("missing authorization_response_iss_parameter_supported in %v", meta)
	}
	methodsRaw, _ := json.Marshal(meta["token_endpoint_auth_methods_supported"])
	if !strings.Contains(string(methodsRaw), `"client_secret_basic"`) {
		t.Fatalf("missing client_secret_basic in %s", methodsRaw)
	}

	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"basicada","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()

	// Register an official Claude client with client_secret_basic and verify consent has no impersonation warning.
	claudeCB := "https://claude.ai/api/mcp/auth_callback"
	regBody, _ := json.Marshal(map[string]any{
		"client_name":                "Claude",
		"redirect_uris":              []string{claudeCB},
		"token_endpoint_auth_method": "client_secret_basic",
	})
	res = postJSON(t, client, ts.URL+"/oauth/register", string(regBody), "")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("register basic %d %s", res.StatusCode, readBody(res))
	}
	var reg map[string]any
	if err := json.NewDecoder(res.Body).Decode(&reg); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	clientID := reg["client_id"].(string)
	clientSecret := reg["client_secret"].(string)
	if clientSecret == "" {
		t.Fatalf("expected client_secret for client_secret_basic: %v", reg)
	}

	verifier := strings.Repeat("v", 64)
	challenge := agentflow.PKCSES256(verifier)
	hop := *client
	hop.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	authURL := ts.URL + "/oauth/authorize?client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape(claudeCB) +
		"&code_challenge=" + url.QueryEscape(challenge) + "&code_challenge_method=S256&state=st1"
	res, err = hop.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	page := readBody(res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("consent status %d %s", res.StatusCode, page)
	}
	if strings.Contains(page, "Its name may impersonate a known app.") {
		t.Fatalf("verified Claude callback should not show impersonation warning")
	}
	if !strings.Contains(page, "claude.ai") {
		t.Fatalf("consent page should still display redirect host")
	}
	csrf := csrfFromHTML(page)
	if csrf == "" {
		t.Fatalf("missing csrf in consent page")
	}

	// Approve and verify iss query param on redirect.
	form := url.Values{
		"_csrf": {csrf}, "client_id": {clientID}, "redirect_uri": {claudeCB},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"st1"},
		"scope": {"jobos"}, "decision": {"approve"},
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/oauth/authorize", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err = hop.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Query().Get("iss") != ts.URL {
		t.Fatalf("authorize approve redirect iss=%q want %q (%s)", loc.Query().Get("iss"), ts.URL, loc.String())
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("missing code in %s", loc.String())
	}

	// Token exchange helpers
	postToken := func(vals url.Values, useBasic bool, bUser, bPass string) *http.Response {
		t.Helper()
		r, err := http.NewRequest(http.MethodPost, ts.URL+"/oauth/token", strings.NewReader(vals.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if useBasic {
			r.SetBasicAuth(bUser, bPass)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	baseForm := func() url.Values {
		return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {claudeCB}, "code_verifier": {verifier}}
	}

	// Wrong secret via Basic auth -> 401
	res = postToken(baseForm(), true, url.QueryEscape(clientID), url.QueryEscape("wrong-secret"))
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong basic secret: got %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()

	// Mismatched Basic auth and form client_id -> 401
	mismatch := baseForm()
	mismatch.Set("client_id", "jhmcp_cid_other")
	res = postToken(mismatch, true, url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("mismatched client_id: got %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()

	// POST secret instead of Basic auth for client_secret_basic client -> 401
	postMethod := baseForm()
	postMethod.Set("client_id", clientID)
	postMethod.Set("client_secret", clientSecret)
	res = postToken(postMethod, false, "", "")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("post auth on basic client: got %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()

	// Valid Basic auth (URL-encoded per RFC 6749 §2.3.1) -> 200
	res = postToken(baseForm(), true, url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	body := readBody(res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "jhmcp_at_") {
		t.Fatalf("valid basic exchange: %d %s", res.StatusCode, body)
	}
	var tok map[string]any
	_ = json.Unmarshal([]byte(body), &tok)
	access := tok["access_token"].(string)

	// MCP initialize accepts protocolVersion 2025-11-25.
	initRes := mcpCall(t, ts.URL, access, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"Claude"}}}`)
	initBody := readBody(initRes)
	if initRes.StatusCode != http.StatusOK || !strings.Contains(initBody, `"protocolVersion":"2025-11-25"`) {
		t.Fatalf("initialize 2025-11-25: %d %s", initRes.StatusCode, initBody)
	}

	// Pre-consented GET redirect also carries iss.
	res, err = hop.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("pre-consented redirect status %d", res.StatusCode)
	}
	loc, _ = url.Parse(res.Header.Get("Location"))
	if loc.Query().Get("iss") != ts.URL {
		t.Fatalf("pre-consented redirect iss=%q want %q", loc.Query().Get("iss"), ts.URL)
	}

	// Public ("none") client rejects Basic auth with a wrong non-empty secret.
	pubRes := postJSON(t, client, ts.URL+"/oauth/register", `{"client_name":"Cursor","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"none"}`, "")
	var pubReg map[string]any
	if err := json.NewDecoder(pubRes.Body).Decode(&pubReg); err != nil {
		t.Fatal(err)
	}
	pubRes.Body.Close()
	pubID := pubReg["client_id"].(string)
	res = postToken(url.Values{"grant_type": {"authorization_code"}, "code": {"x"}, "redirect_uri": {"http://127.0.0.1:9/cb"}, "code_verifier": {verifier}}, true, pubID, "unexpected")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("none client with basic secret: got %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
}

func TestOAuthPersistsAcrossReload(t *testing.T) {
	telemetry.Init(telemetry.Options{Exporter: "none", ServiceName: "jobos-hub-test"})
	db := store.NewMemory()
	srv := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	res := postJSON(t, http.DefaultClient, ts.URL+"/oauth/register", `{"client_name":"Keep","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"none"}`, "")
	body := readBody(res)
	if res.StatusCode != 201 {
		t.Fatalf("register %d %s", res.StatusCode, body)
	}
	var registered map[string]any
	_ = json.Unmarshal([]byte(body), &registered)
	clientID := registered["client_id"].(string)
	ts.Close()

	reloaded := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	if _, ok, err := reloaded.Flow.Client(clientID); err != nil || !ok {
		t.Fatalf("client %s missing after load", clientID)
	}
}

func TestOAuthWorksAcrossServerInstances(t *testing.T) {
	telemetry.Init(telemetry.Options{Exporter: "none", ServiceName: "jobos-hub-test"})
	db := store.NewMemory()
	serverA := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	serverB := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	tsA, tsB := httptest.NewServer(serverA.Router()), httptest.NewServer(serverB.Router())
	defer tsA.Close()
	defer tsB.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	res := postJSON(t, client, tsA.URL+"/api/auth/signup", `{"username":"oauthmulti","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, tsA.URL+"/oauth/register", `{"client_name":"Connector Test","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"none"}`, "")
	var registered map[string]any
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("register %d %s", res.StatusCode, readBody(res))
	}
	if err := json.NewDecoder(res.Body).Decode(&registered); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	clientID := registered["client_id"].(string)
	verifier := strings.Repeat("a", 64)
	challenge := agentflow.PKCSES256(verifier)
	code := oauthAuthorizeCode(t, client, tsA.URL, clientID, challenge)
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code}, "redirect_uri": {"http://127.0.0.1:9/cb"}, "code_verifier": {verifier}}
	res, err := client.PostForm(tsB.URL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	var tokens map[string]any
	if res.StatusCode != http.StatusOK {
		t.Fatalf("exchange on instance B: %d %s", res.StatusCode, readBody(res))
	}
	if err = json.NewDecoder(res.Body).Decode(&tokens); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	access := tokens["access_token"].(string)
	refresh := tokens["refresh_token"].(string)
	if _, reason, err := serverA.Flow.GrantForAccess(access); err != nil || reason != "" {
		t.Fatalf("access rejected on instance A: reason=%s err=%v", reason, err)
	}
	accessDigest := sha256.Sum256([]byte(access))
	grant, err := db.OAuthGrantByAccessHash(context.Background(), hex.EncodeToString(accessDigest[:]), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	grant.AccessExpiresAt = "2000-01-01T00:00:00Z"
	if err = db.SaveOAuthGrant(context.Background(), grant); err != nil {
		t.Fatal(err)
	}
	if _, reason, err := serverA.Flow.GrantForAccess(access); err != nil || reason != "invalid_token" {
		t.Fatalf("expired access accepted from stale local cache: reason=%s err=%v", reason, err)
	}

	// A refresh on the other instance rotates the shared grant.
	res, err = client.PostForm(tsA.URL+"/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refresh}})
	if err != nil {
		t.Fatal(err)
	}
	var rotated map[string]any
	if res.StatusCode != http.StatusOK {
		t.Fatalf("refresh on instance A: %d %s", res.StatusCode, readBody(res))
	}
	if err = json.NewDecoder(res.Body).Decode(&rotated); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	newAccess, oldRefresh := rotated["access_token"].(string), refresh
	if _, reason, err := serverB.Flow.GrantForAccess(newAccess); err != nil || reason != "" {
		t.Fatalf("rotated access rejected on instance B: reason=%s err=%v", reason, err)
	}

	// Reusing a rotated refresh token revokes the grant, even when replay lands elsewhere.
	res, err = client.PostForm(tsB.URL+"/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {oldRefresh}})
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(res)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "invalid_grant") {
		t.Fatalf("replay response %d %s", res.StatusCode, body)
	}
	if _, reason, err := serverA.Flow.GrantForAccess(newAccess); err != nil || reason != "invalid_token" {
		t.Fatalf("replay did not revoke grant: reason=%s err=%v", reason, err)
	}
}

func TestOAuthRejectsUnknownExpiredReusedAndBadPKCECodes(t *testing.T) {
	telemetry.Init(telemetry.Options{Exporter: "none", ServiceName: "jobos-hub-test"})
	db := store.NewMemory()
	srv := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"oauthcases","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/oauth/register", `{"client_name":"Test Client","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"none"}`, "")
	var registered map[string]any
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("register %d %s", res.StatusCode, readBody(res))
	}
	if err := json.NewDecoder(res.Body).Decode(&registered); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	clientID := registered["client_id"].(string)
	verifier := strings.Repeat("b", 64)
	challenge := agentflow.PKCSES256(verifier)
	postCode := func(code, proof string) *http.Response {
		t.Helper()
		r, e := client.PostForm(ts.URL+"/oauth/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code}, "redirect_uri": {"http://127.0.0.1:9/cb"}, "code_verifier": {proof}})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	assertInvalid := func(label string, r *http.Response) {
		t.Helper()
		b := readBody(r)
		if r.StatusCode != http.StatusBadRequest || !strings.Contains(b, "invalid_grant") {
			t.Fatalf("%s: %d %s", label, r.StatusCode, b)
		}
	}
	assertInvalid("unknown code", postCode("jhmcp_cd_unknown", verifier))
	badCode := oauthAuthorizeCode(t, client, ts.URL, clientID, challenge)
	assertInvalid("bad PKCE", postCode(badCode, strings.Repeat("c", 64)))
	assertInvalid("bad PKCE code reuse", postCode(badCode, verifier))

	expiredCode, err := srv.Flow.IssueCode(clientID, "account", "user", "http://127.0.0.1:9/cb", challenge)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(expiredCode))
	if err = db.SaveOAuthCode(context.Background(), store.OAuthCode{Hash: hex.EncodeToString(digest[:]), ClientID: clientID, AccountID: "account", UserID: "user", Redirect: "http://127.0.0.1:9/cb", Challenge: challenge, Scope: "jobos", ExpiresAt: "2000-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	assertInvalid("expired code", postCode(expiredCode, verifier))

	reusable := oauthAuthorizeCode(t, client, ts.URL, clientID, challenge)
	r := postCode(reusable, verifier)
	var issued map[string]any
	if r.StatusCode != http.StatusOK {
		t.Fatalf("valid code %d %s", r.StatusCode, readBody(r))
	}
	if err = json.NewDecoder(r.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	assertInvalid("reused code", postCode(reusable, verifier))
}

func TestNextLoopMemoryGate(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"loopada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true,"email":false}`)
	start := mcpToolText(t, ts.URL, access, session, 4, "start_loop", `{"lane":"find"}`)
	var started struct {
		LoopID string `json:"loop_id"`
	}
	if err := json.Unmarshal([]byte(start), &started); err != nil || started.LoopID == "" {
		t.Fatalf("start_loop %s", start)
	}
	missingText, missingErr := mcpToolResult(t, ts.URL, access, session, 5, "next_loop", `{"loop_id":"`+started.LoopID+`"}`)
	if !missingErr || !strings.Contains(missingText, "status is running") {
		t.Fatalf("expected status required %v %s", missingErr, missingText)
	}
	blocked := mcpToolText(t, ts.URL, access, session, 6, "next_loop", `{"loop_id":"`+started.LoopID+`","status":"running"}`)
	if !strings.Contains(blocked, "blocked_on_memory") {
		t.Fatalf("expected memory gate %s", blocked)
	}
	ok := mcpToolText(t, ts.URL, access, session, 7, "next_loop", `{"loop_id":"`+started.LoopID+`","status":"running","memory_report":{"nothing_new":true,"reason":"still searching"}}`)
	if strings.Contains(ok, `"blocked_on_memory": true`) {
		t.Fatalf("nothing_new should continue %s", ok)
	}
	ended := mcpToolText(t, ts.URL, access, session, 8, "end_loop", `{"loop_id":"`+started.LoopID+`"}`)
	if !strings.Contains(ended, `"status": "ended"`) && !strings.Contains(ended, `"status":"ended"`) {
		t.Fatalf("end_loop %s", ended)
	}
}

func TestMemoryGraphHidesPeopleFromDiscovery(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"graphada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	created := postJSON(t, client, ts.URL+"/api/people", `{"name":"Secret Contact Name","company":"Acme","title":"VP Eng"}`, csrf)
	body := readBody(created)
	if created.StatusCode != 201 {
		t.Fatalf("person %d %s", created.StatusCode, body)
	}
	var person struct {
		Person struct {
			ID string `json:"id"`
		} `json:"person"`
	}
	if err := json.Unmarshal([]byte(body), &person); err != nil || person.Person.ID == "" {
		t.Fatalf("person id %s", body)
	}
	note := `{"pod":"common","kind":"hub_note","title":"Hiring manager note","body":"Talked to the VP about the hiring bar for this team.","person_id":"` + person.Person.ID + `","company":"Acme"}`
	mem := postJSON(t, client, ts.URL+"/api/memory/items", note, csrf)
	if mem.StatusCode != 201 && mem.StatusCode != 200 {
		t.Fatalf("memory %d %s", mem.StatusCode, readBody(mem))
	}
	mem.Body.Close()
	adminGraph, err := client.Get(ts.URL + "/api/memory/graph")
	if err != nil {
		t.Fatal(err)
	}
	adminBody := readBody(adminGraph)
	if adminGraph.StatusCode != 200 || !strings.Contains(adminBody, "Secret Contact Name") {
		t.Fatalf("admin graph %d %s", adminGraph.StatusCode, adminBody)
	}
	discovery := mintTrack(t, client, ts.URL, csrf, "discovery")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/memory/graph", nil)
	req.Header.Set("Authorization", "Bearer "+discovery)
	hidden, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	hiddenBody := readBody(hidden)
	if hidden.StatusCode != 200 {
		t.Fatalf("discovery graph %d %s", hidden.StatusCode, hiddenBody)
	}
	if strings.Contains(hiddenBody, "Secret Contact Name") {
		t.Fatalf("discovery graph leaked people: %s", hiddenBody)
	}
}

func TestFindLoopPersistsDoneAtCap(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"capada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	jobs := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		jobs = append(jobs, `{"id":"cap-job-`+itoa(i)+`","company":"Cap Co","title":"Eng `+itoa(i)+`","status":"apply_ready"}`)
	}
	_ = mcpToolText(t, ts.URL, access, session, 2, "import_jobs", `{"jobs":[`+strings.Join(jobs, ",")+`]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 4, "report_capabilities", `{"browser":true,"email":false}`)
	started := mcpToolText(t, ts.URL, access, session, 5, "start_loop", `{"lane":"find"}`)
	if !strings.Contains(started, `"shortlist_count": 12`) && !strings.Contains(started, `"shortlist_count":12`) {
		t.Fatalf("expected cap fact %s", started)
	}
	if !strings.Contains(started, "You decide") {
		t.Fatalf("expected recipe %s", started)
	}
	var loop struct {
		LoopID string `json:"loop_id"`
	}
	if err := json.Unmarshal([]byte(started), &loop); err != nil || loop.LoopID == "" {
		t.Fatalf("start_loop %s", started)
	}
	reported := mcpToolText(t, ts.URL, access, session, 6, "next_loop", `{"loop_id":"`+loop.LoopID+`","status":"done","note":"shortlist cap","memory_report":{"nothing_new":true,"reason":"cap"}}`)
	if !strings.Contains(reported, `"status": "done"`) && !strings.Contains(reported, `"status":"done"`) {
		t.Fatalf("expected agent-reported done %s", reported)
	}
}
