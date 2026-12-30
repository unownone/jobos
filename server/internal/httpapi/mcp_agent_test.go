package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/unownone/jobos/server/internal/agentflow"
)

func TestAgentMCPConnect(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ada","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	if res.StatusCode != 200 {
		t.Fatalf("candidate %s", readBody(res))
	}
	res.Body.Close()

	res = postJSON(t, client, ts.URL+"/oauth/register", `{"client_name":"Cursor","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"none"}`, "")
	body := readBody(res)
	if res.StatusCode != 201 || !strings.Contains(body, "jhmcp_cid_") {
		t.Fatalf("register %d %s", res.StatusCode, body)
	}
	var registered map[string]any
	if err := json.Unmarshal([]byte(body), &registered); err != nil {
		t.Fatal(err)
	}
	clientID := registered["client_id"].(string)
	verifier := strings.Repeat("a", 64)
	challenge := agentflow.PKCSES256(verifier)
	code := oauthAuthorizeCode(t, client, ts.URL, clientID, challenge)

	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code}, "redirect_uri": {"http://127.0.0.1:9/cb"}, "code_verifier": {verifier}}
	res, err := client.PostForm(ts.URL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	body = readBody(res)
	if res.StatusCode != 200 || !strings.Contains(body, "jhmcp_at_") {
		t.Fatalf("token %d %s", res.StatusCode, body)
	}
	if !strings.Contains(body, `"expires_in":600`) && !strings.Contains(body, `"expires_in": 600`) {
		t.Fatalf("access ttl %s", body)
	}
	var tok map[string]any
	_ = json.Unmarshal([]byte(body), &tok)
	access := tok["access_token"].(string)

	meta, err := client.Get(ts.URL + "/.well-known/oauth-protected-resource/mcp")
	if err != nil || meta.StatusCode != 200 || !strings.Contains(readBody(meta), "/mcp") {
		t.Fatal("metadata")
	}
	denied, _ := client.Get(ts.URL + "/mcp")
	if denied.StatusCode != 401 || !strings.Contains(denied.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("unauthenticated get mcp %d %s", denied.StatusCode, denied.Header.Get("WWW-Authenticate"))
	}
	denied.Body.Close()
	authedGetReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/mcp", nil)
	authedGetReq.Header.Set("Authorization", "Bearer "+access)
	authedGet, err := http.DefaultClient.Do(authedGetReq)
	if err != nil {
		t.Fatal(err)
	}
	if authedGet.StatusCode != 405 || authedGet.Header.Get("Allow") != "POST, DELETE" {
		t.Fatalf("authenticated get mcp %d Allow=%q", authedGet.StatusCode, authedGet.Header.Get("Allow"))
	}
	authedGet.Body.Close()

	init := mcpCall(t, ts.URL, access, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"Cursor"}}}`)
	session := init.Header.Get("Mcp-Session-Id")
	initBody := readBody(init)
	if init.StatusCode != 200 || session == "" || !strings.Contains(initBody, "jobos") {
		t.Fatalf("init %d %s", init.StatusCode, initBody)
	}
	assertAgentInstructions(t, initBody)
	if _, bad := mcpToolResult(t, ts.URL, access, session, 10, "list_jobs", "{}"); !bad {
		t.Fatal("unclaimed session allowed")
	}
	mcpToolText(t, ts.URL, access, session, 11, "identify", `{"name":"finder-one","track":"discovery"}`)
	lanes := mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_session_lanes","arguments":{"lanes":["find","apply"]}}}`)
	lanesBody := readBody(lanes)
	if lanes.StatusCode != 200 || !strings.Contains(lanesBody, "find") {
		t.Fatalf("lanes %d %s", lanes.StatusCode, lanesBody)
	}
	caps := mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"report_capabilities","arguments":{"browser":true,"email":false}}}`)
	capsBody := readBody(caps)
	if !strings.Contains(capsBody, "reported") {
		t.Fatal(capsBody)
	}
	eval := mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"evaluate_lane","arguments":{"lane":"find"}}}`)
	evalBody := readBody(eval)
	if !strings.Contains(evalBody, "job-discovery") || strings.Contains(evalBody, `"isError":true`) {
		t.Fatal(evalBody)
	}
	start := mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"start_loop","arguments":{"lane":"find"}}}`)
	startBody := readBody(start)
	if !strings.Contains(startBody, "create_job") {
		t.Fatalf("loop %s", startBody)
	}
	status, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/agent/status", nil)
	status.Header.Set("X-CSRF", csrf)
	res, err = client.Do(status)
	if err != nil {
		t.Fatal(err)
	}
	statusBody := readBody(res)
	if !strings.Contains(statusBody, `"connections"`) {
		t.Fatal(statusBody)
	}

	identBody := mcpToolText(t, ts.URL, access, session, 6, "identify", `{"name":"finder-one","track":"discovery"}`)
	if !strings.Contains(identBody, "finder-one") {
		t.Fatalf("identify %s", identBody)
	}
	statusAfter, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/agent/status", nil)
	statusAfter.Header.Set("X-CSRF", csrf)
	resAfter, err := client.Do(statusAfter)
	if err != nil {
		t.Fatal(err)
	}
	afterBody := readBody(resAfter)
	if !strings.Contains(afterBody, `"lane":"find"`) && !strings.Contains(afterBody, `"lane": "find"`) {
		t.Fatalf("status missing current loop %s", afterBody)
	}
	ident2Body := mcpToolText(t, ts.URL, access, session, 7, "identify", `{"name":"finder-one","track":"application"}`)
	var identity struct {
		Name   string
		Shared bool
		Agents []agentflow.AgentIdentity
	}
	if json.Unmarshal([]byte(ident2Body), &identity) != nil || identity.Shared || len(identity.Agents) != 1 || identity.Name != "finder-one" || identity.Agents[0].Track != "application" {
		t.Fatalf("controller changed on track switch: %s", ident2Body)
	}
	worker := mcpToolText(t, ts.URL, access, session, 11, "report_worker", `{"name":"research assistant","task":"Check role","status":"running"}`)
	var ref struct {
		ID string `json:"worker_id"`
	}
	if json.Unmarshal([]byte(worker), &ref) != nil || ref.ID == "" {
		t.Fatal(worker)
	}
	check := func(count int) {
		t.Helper()
		snapshot := mcpToolText(t, ts.URL, access, session, 12, "get_controllers", `{}`)
		var data struct {
			Controllers []struct {
				Workers []map[string]any
				Audit   []controllerEntry
				Name    string
			}
		}
		if json.Unmarshal([]byte(snapshot), &data) != nil || len(data.Controllers) != 1 || len(data.Controllers[0].Workers) != count || len(data.Controllers[0].Audit) == 0 || data.Controllers[0].Name != "finder-one" || strings.Contains(snapshot, access) {
			t.Fatalf("bad controller snapshot: %s", snapshot)
		}
	}
	check(1)
	finish := `{"worker_id":"` + ref.ID + `","status":"completed"}`
	mcpToolText(t, ts.URL, access, session, 13, "report_worker", finish)
	check(0)
	if _, failed := mcpToolResult(t, ts.URL, access, session, 14, "report_worker", finish); !failed {
		t.Fatal("accepted a terminal worker")
	}
	second := mcpCall(t, ts.URL, access, "", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	other := second.Header.Get("Mcp-Session-Id")
	readBody(second)
	if other == session {
		t.Fatal("shared identity")
	}
	if _, bad := mcpToolResult(t, ts.URL, access, other, 8, "identify", `{"name":" "}`); !bad {
		t.Fatal("blank claim accepted")
	}
	childBody := mcpToolText(t, ts.URL, access, other, 7, "identify", `{"name":"apply-two","parent":"finder-one","track":"application"}`)
	check(1) // A named child session is nested under the same grant.
	activity := mcpToolText(t, ts.URL, access, other, 9, "list_agents", "{}")
	for _, want := range []string{session, other, "finder-one", "apply-two", "parent", "start_loop"} {
		if !strings.Contains(activity, want) {
			t.Fatal(activity)
		}
	}
	if !strings.Contains(childBody, "apply-two") {
		t.Fatal(childBody)
	}
	keyDenied := mcpCall(t, ts.URL, "jh_agt_notallowed", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"Nope"}}}`)
	if keyDenied.StatusCode != 401 || !strings.Contains(keyDenied.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("api key mcp %d %s %s", keyDenied.StatusCode, keyDenied.Header.Get("WWW-Authenticate"), readBody(keyDenied))
	}

	evalApplyBody := mcpToolText(t, ts.URL, access, session, 8, "evaluate_lane", `{"lane":"apply"}`)
	if strings.Contains(evalApplyBody, "lane not in this session") || strings.Contains(evalApplyBody, "ask the human") {
		t.Fatalf("lane switch blocked: %s", evalApplyBody)
	}
}

func oauthAuthorizeCode(t *testing.T, client *http.Client, base, clientID, challenge string) string {
	t.Helper()
	hop := *client
	hop.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	u := base + "/oauth/authorize?client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape("http://127.0.0.1:9/cb") +
		"&code_challenge=" + url.QueryEscape(challenge) + "&code_challenge_method=S256&state=st"
	res, err := hop.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == http.StatusOK {
		page := readBody(res)
		csrf := csrfFromHTML(page)
		if csrf == "" || !strings.Contains(page, "unverified") {
			t.Fatalf("consent page %s", page)
		}
		form := url.Values{
			"_csrf": {csrf}, "client_id": {clientID}, "redirect_uri": {"http://127.0.0.1:9/cb"},
			"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"st"},
			"scope": {"jobos"}, "decision": {"approve"},
		}
		req, err := http.NewRequest(http.MethodPost, base+"/oauth/authorize", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		// A browser form cannot set X-CSRF. The consent page posts _csrf instead.
		res, err = hop.Do(req)
		if err != nil {
			t.Fatal(err)
		}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize %d %s", res.StatusCode, readBody(res))
	}
	parsed, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := parsed.Query().Get("code")
	if code == "" {
		t.Fatalf("missing code in %s", res.Header.Get("Location"))
	}
	return code
}

func csrfFromHTML(page string) string {
	const needle = `name="_csrf" value="`
	i := strings.Index(page, needle)
	if i < 0 {
		return ""
	}
	rest := page[i+len(needle):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func assertAgentInstructions(t *testing.T, body string) {
	t.Helper()
	for _, want := range []string{
		"If end_loop returns nudge, tell the human and do not start the next loop until they agree.",
		"Find uses the Indeed MCP when adopted; if it needs a login, ask, then keep searching public pages.",
		"Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF.",
		"If the candidate is not onboarded, stop and tell the human to finish /onboarding. Do not invent one.",
		"call route_ask first",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("agent instructions missing %q", want)
		}
	}
}

func mcpCall(t *testing.T, base, token, session, payload string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
