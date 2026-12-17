package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
)

func TestCSPFormSourcePathOnlyScheme(t *testing.T) {
	if got := cspFormSource("cursor:/callback"); got != "cursor:" {
		t.Fatalf("path-only %q", got)
	}
	if got := cspFormSource("cursor://anysphere.cursor-mcp/oauth/callback"); got != "cursor://anysphere.cursor-mcp" {
		t.Fatalf("host %q", got)
	}
	if got := cspFormSource("https://client.example/callback"); got != "https://client.example" {
		t.Fatalf("https %q", got)
	}
	if cspFormSource("http:/evil.example/cb") != "" || cspFormSource("javascript:alert(1)") != "" || cspFormSource("cursor:") != "" {
		t.Fatal("rejected scheme leaked into form-action")
	}

	ts := testServer(t)
	defer ts.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ada","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/oauth/register", `{"client_name":"Native","redirect_uris":["cursor:/callback"],"token_endpoint_auth_method":"none"}`, "")
	regBody := readBody(res)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("register %d %s", res.StatusCode, regBody)
	}
	var registered map[string]any
	if err := json.Unmarshal([]byte(regBody), &registered); err != nil {
		t.Fatal(err)
	}
	clientID, _ := registered["client_id"].(string)
	base, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	var session *http.Cookie
	for _, ck := range jar.Cookies(base) {
		if ck.Name == cookieSession {
			session = ck
		}
	}
	if session == nil || clientID == "" {
		t.Fatal("missing session or client")
	}
	q := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {"cursor:/callback"},
		"code_challenge":        {agentflow.PKCSES256(strings.Repeat("a", 64))},
		"code_challenge_method": {"S256"},
		"state":                 {"st"},
	}
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/oauth/authorize?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(session)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page := readBody(res)
	csp := res.Header.Get("Content-Security-Policy")
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Connect an unverified app") {
		t.Fatalf("consent %d %s", res.StatusCode, page)
	}
	if !strings.Contains(csp, " cursor:") || strings.Contains(csp, "cursor://") {
		t.Fatalf("csp %s", csp)
	}
}

func TestSessionCSRFValid(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{}
	sessionHash := hash("session-token")
	cases := []struct {
		name   string
		method string
		path   string
		header string
		cookie string
		form   string
		oauth  string
		want   bool
	}{
		{name: "header matches session", method: http.MethodPost, path: "/api/jobs", header: "session-token", cookie: "session-token", want: true},
		{name: "api ignores consent field", method: http.MethodPost, path: "/api/jobs", cookie: "session-token", form: "once", oauth: "once", want: false},
		{name: "consent form matches oauth cookie", method: http.MethodPost, path: "/oauth/authorize", form: "once", oauth: "once", want: true},
		{name: "wrong header still allows consent field", method: http.MethodPost, path: "/oauth/authorize", header: "nope", cookie: "session-token", form: "once", oauth: "once", want: true},
		{name: "consent form mismatch", method: http.MethodPost, path: "/oauth/authorize", form: "nope", oauth: "once", want: false},
		{name: "consent form missing cookie", method: http.MethodPost, path: "/oauth/authorize", form: "once", want: false},
		{name: "empty consent post", method: http.MethodPost, path: "/oauth/authorize", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{}
			if tc.form != "" {
				form.Set("_csrf", tc.form)
			}
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tc.header != "" {
				req.Header.Set("X-CSRF", tc.header)
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: cookieCSRF, Value: tc.cookie})
			}
			if tc.oauth != "" {
				req.AddCookie(&http.Cookie{Name: cookieOAuthCSRF, Value: tc.oauth})
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = req
			if got := s.sessionCSRFValid(c, sessionHash); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestOAuthConsentApproveWithoutXCSRFHeader(t *testing.T) {
	fix, closeFn := openConsent(t)
	defer closeFn()
	res := submitConsent(t, fix, "approve", fix.csrf)
	body := readBody(res)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("approve %d %s", res.StatusCode, body)
	}
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Query().Get("code") == "" || loc.Query().Get("state") != "st" || loc.Host != "client.example" {
		t.Fatalf("location %s", res.Header.Get("Location"))
	}
}

func TestOAuthConsentDenyWithoutXCSRFHeader(t *testing.T) {
	fix, closeFn := openConsent(t)
	defer closeFn()
	res := submitConsent(t, fix, "deny", fix.csrf)
	body := readBody(res)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("deny %d %s", res.StatusCode, body)
	}
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Query().Get("error") != "access_denied" || loc.Query().Get("state") != "st" {
		t.Fatalf("location %s", res.Header.Get("Location"))
	}
}

func TestOAuthConsentRejectsForgedFormToken(t *testing.T) {
	fix, closeFn := openConsent(t)
	defer closeFn()
	res := submitConsent(t, fix, "approve", "forged-token")
	body := readBody(res)
	if res.StatusCode != http.StatusForbidden || !strings.Contains(body, "missing or invalid X-CSRF") {
		t.Fatalf("forged %d %s", res.StatusCode, body)
	}
}

func TestMutatingAPIStillRequiresXCSRFHeader(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ada","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("candidate %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Acme","title":"Eng","status":"discovered"}`, "")
	body := readBody(res)
	if res.StatusCode != http.StatusForbidden || !strings.Contains(body, "missing or invalid X-CSRF") {
		t.Fatalf("missing header %d %s", res.StatusCode, body)
	}
	res = postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Acme","title":"Eng","status":"discovered"}`, csrf)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("with header %d %s", res.StatusCode, readBody(res))
	}
}

type consentFix struct {
	ts        *httptest.Server
	session   *http.Cookie
	hubCSRF   *http.Cookie
	oauthCSRF *http.Cookie
	clientID  string
	challenge string
	csrf      string
}

func openConsent(t *testing.T) (consentFix, func()) {
	t.Helper()
	ts := testServer(t)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ada","password":"long-enough"}`, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = postJSON(t, client, ts.URL+"/oauth/register", `{"client_name":"Cursor","redirect_uris":["https://client.example/callback"],"token_endpoint_auth_method":"none"}`, "")
	regBody := readBody(res)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("register %d %s", res.StatusCode, regBody)
	}
	var registered map[string]any
	if err := json.Unmarshal([]byte(regBody), &registered); err != nil {
		t.Fatal(err)
	}
	clientID, _ := registered["client_id"].(string)
	if clientID == "" {
		t.Fatalf("client id %s", regBody)
	}
	base, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	fix := consentFix{ts: ts, clientID: clientID, challenge: agentflow.PKCSES256(strings.Repeat("a", 64))}
	for _, ck := range jar.Cookies(base) {
		switch ck.Name {
		case cookieSession:
			fix.session = ck
		case cookieCSRF:
			fix.hubCSRF = ck
		}
	}
	if fix.session == nil || fix.hubCSRF == nil {
		t.Fatal("missing session cookies")
	}
	q := url.Values{
		"client_id":             {fix.clientID},
		"redirect_uri":          {"https://client.example/callback"},
		"code_challenge":        {fix.challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"st"},
		"scope":                 {"jobos"},
	}
	// Cross-site top-level GET: SameSite=Strict hub_csrf is not sent.
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/oauth/authorize?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(fix.session)
	hop := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = hop.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "form-action 'self' "+ts.URL+" https://client.example") {
		t.Fatalf("csp %s", res.Header.Get("Content-Security-Policy"))
	}
	page := readBody(res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("consent page %d %s", res.StatusCode, page)
	}
	for _, ck := range res.Cookies() {
		if ck.Name == cookieOAuthCSRF {
			fix.oauthCSRF = ck
		}
	}
	if fix.oauthCSRF == nil || fix.oauthCSRF.Value == "" || !fix.oauthCSRF.HttpOnly || fix.oauthCSRF.SameSite != http.SameSiteLaxMode || fix.oauthCSRF.Path != "/oauth/authorize" {
		t.Fatalf("oauth csrf cookie %#v", fix.oauthCSRF)
	}
	fix.csrf = csrfFromHTML(page)
	if fix.csrf == "" || fix.csrf != fix.oauthCSRF.Value {
		t.Fatalf("form token %q cookie %q", fix.csrf, fix.oauthCSRF.Value)
	}
	return fix, ts.Close
}

func submitConsent(t *testing.T, fix consentFix, decision, csrf string) *http.Response {
	t.Helper()
	form := url.Values{
		"_csrf":                 {csrf},
		"client_id":             {fix.clientID},
		"redirect_uri":          {"https://client.example/callback"},
		"code_challenge":        {fix.challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"st"},
		"scope":                 {"jobos"},
		"decision":              {decision},
	}
	post, err := http.NewRequest(http.MethodPost, fix.ts.URL+"/oauth/authorize", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(fix.session)
	post.AddCookie(fix.hubCSRF)
	post.AddCookie(fix.oauthCSRF)
	hop := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hop.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestConsentEscapesClient(t *testing.T) {
	var page strings.Builder
	err := consentPage.Execute(&page, gin.H{"Name": "<script>bad()</script>", "Host": "example.org", "Warn": true})
	if err != nil || strings.Contains(page.String(), "<script>") || !strings.Contains(page.String(), "impersonate") {
		t.Fatalf("unsafe consent page or missing warning: %v", err)
	}
}
