package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/unownone/jobos/server/internal/agentflow"
)

func TestMCPProductAuth(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()

	bare, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	bare.Header.Set("Content-Type", "application/json")
	denied, err := http.DefaultClient.Do(bare)
	if err != nil {
		t.Fatal(err)
	}
	if denied.StatusCode != http.StatusUnauthorized || !strings.Contains(denied.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("unauthenticated mcp %d %s %s", denied.StatusCode, denied.Header.Get("WWW-Authenticate"), readBody(denied))
	}

	keyDenied := mcpCall(t, ts.URL, "jh_agt_notallowed", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"Nope"}}}`)
	if keyDenied.StatusCode != http.StatusUnauthorized || !strings.Contains(keyDenied.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("api key mcp %d %s", keyDenied.StatusCode, keyDenied.Header.Get("WWW-Authenticate"))
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/oauth/register", `{"client_name":"Product","redirect_uris":["http://127.0.0.1:9/cb"],"token_endpoint_auth_method":"none"}`, "")
	var registered map[string]any
	_ = json.Unmarshal([]byte(readBody(res)), &registered)
	clientID, _ := registered["client_id"].(string)
	if clientID == "" {
		t.Fatalf("register %#v", registered)
	}
	verifier := strings.Repeat("c", 64)
	challenge := agentflow.PKCSES256(verifier)
	authPath := "/oauth/authorize?client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape("http://127.0.0.1:9/cb") +
		"&code_challenge=" + url.QueryEscape(challenge) + "&code_challenge_method=S256&state=st"
	hop := *client
	hop.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	pageRes, err := hop.Get(ts.URL + authPath)
	if err != nil {
		t.Fatal(err)
	}
	page := readBody(pageRes)
	if pageRes.StatusCode != http.StatusOK || !strings.Contains(page, "Create an account or log in") {
		t.Fatalf("oauth account page %d %s", pageRes.StatusCode, page)
	}

	formToken := between(page, `name="_csrf" value="`, `"`)
	if formToken == "" {
		t.Fatalf("account form missing csrf %s", page)
	}
	form := url.Values{"identifier": {"ada@product.test"}, "password": {"long-enough"}, "next": {authPath}, "_csrf": {formToken}}
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/oauth/account", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	created, err := hop.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	createdPage := readBody(created)
	recovery := between(createdPage, `id="recovery-code"><code>`, "</code>")
	if created.StatusCode != http.StatusOK || !strings.HasPrefix(recovery, "jhrec_") {
		t.Fatalf("recovery page %d %s", created.StatusCode, createdPage)
	}

	code := oauthAuthorizeCode(t, client, ts.URL, clientID, challenge)
	tokenForm := "grant_type=authorization_code&client_id=" + clientID + "&code=" + code + "&redirect_uri=http://127.0.0.1:9/cb&code_verifier=" + verifier
	tokenReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/oauth/token", strings.NewReader(tokenForm))
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenRes, err := client.Do(tokenReq)
	if err != nil {
		t.Fatal(err)
	}
	var tok map[string]any
	_ = json.Unmarshal([]byte(readBody(tokenRes)), &tok)
	access, _ := tok["access_token"].(string)
	if access == "" || strings.Contains(access, recovery) {
		t.Fatalf("token %#v", tok)
	}
	init := mcpCall(t, ts.URL, access, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"Product"}}}`)
	session := init.Header.Get("Mcp-Session-Id")
	initBody := readBody(init)
	if !strings.Contains(initBody, "ask that one field") || strings.Contains(initBody, recovery) {
		t.Fatalf("initialize %s", initBody)
	}
	started := mcpToolText(t, ts.URL, access, session, 2, "get_started", `{}`)
	if strings.Contains(started, recovery) || strings.Contains(started, "long-enough") {
		t.Fatalf("get_started leaked a secret %s", started)
	}
	if !strings.Contains(started, `"onboarded": false`) && !strings.Contains(started, `"onboarded":false`) {
		t.Fatalf("new account should not be onboarded %s", started)
	}

	secret := mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"route_ask","arguments":{"text":"find jobs","password":"long-enough"}}}`)
	secretBody := readBody(secret)
	if !strings.Contains(secretBody, "passwords are not accepted as tool arguments") {
		t.Fatalf("password argument %s", secretBody)
	}

	fresh, _ := cookiejar.New(nil)
	again := &http.Client{Jar: fresh, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	loginRecovery(t, again, ts.URL, "ada@product.test", recovery)
	loginRecovery(t, again, ts.URL, "ada@product.test", recovery)

	rotatePageRes, err := client.Get(ts.URL + "/oauth/account")
	if err != nil {
		t.Fatal(err)
	}
	rotateHTML := readBody(rotatePageRes)
	csrf := between(rotateHTML, `name="_csrf" value="`, `"`)
	if csrf == "" {
		t.Fatalf("rotate page %s", rotateHTML)
	}
	rotateReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/oauth/account", strings.NewReader(url.Values{"action": {"rotate"}, "_csrf": {csrf}, "next": {"/oauth/authorize"}}.Encode()))
	rotateReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rotated, err := client.Do(rotateReq)
	if err != nil {
		t.Fatal(err)
	}
	rotatedPage := readBody(rotated)
	nextCode := between(rotatedPage, `id="recovery-code"><code>`, "</code>")
	if !strings.HasPrefix(nextCode, "jhrec_") || nextCode == recovery {
		t.Fatalf("rotate %s", rotatedPage)
	}
	stale, _ := cookiejar.New(nil)
	staleClient := &http.Client{Jar: stale, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	staleCSRF := accountFormCSRF(t, staleClient, ts.URL)
	staleRes := postAccount(t, staleClient, ts.URL, url.Values{"identifier": {"ada@product.test"}, "recovery_code": {recovery}, "next": {"/oauth/authorize"}, "_csrf": {staleCSRF}})
	if staleRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old recovery %d %s", staleRes.StatusCode, readBody(staleRes))
	}
	loginRecovery(t, staleClient, ts.URL, "ada@product.test", nextCode)
}

func loginRecovery(t *testing.T, client *http.Client, base, ident, code string) {
	t.Helper()
	token := accountFormCSRF(t, client, base)
	res := postAccount(t, client, base, url.Values{"identifier": {ident}, "recovery_code": {code}, "next": {"/oauth/authorize"}, "_csrf": {token}})
	if res.StatusCode != http.StatusFound {
		t.Fatalf("recovery login %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
}

func accountFormCSRF(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	u, err := url.Parse(base + "/oauth/account")
	if err != nil {
		t.Fatal(err)
	}
	if client.Jar != nil {
		for _, ck := range client.Jar.Cookies(u) {
			if ck.Name == cookieAccountCSRF && ck.Value != "" {
				return ck.Value
			}
		}
	}
	res, err := client.Get(base + "/oauth/account")
	if err != nil {
		t.Fatal(err)
	}
	page := readBody(res)
	token := between(page, `name="_csrf" value="`, `"`)
	if token == "" || !strings.Contains(page, "Create an account or log in") {
		t.Fatalf("account form token missing: %s", page)
	}
	return token
}

func sessionCookieSet(res *http.Response) bool {
	for _, line := range res.Header.Values("Set-Cookie") {
		if !strings.HasPrefix(line, cookieSession+"=") {
			continue
		}
		value, _, _ := strings.Cut(strings.TrimPrefix(line, cookieSession+"="), ";")
		if value != "" {
			return true
		}
	}
	return false
}

func TestAccountLoginRequiresCSRF(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	bare := postAccount(t, client, ts.URL, url.Values{"identifier": {"ada@csrf.test"}, "password": {"long-enough"}})
	barePage := readBody(bare)
	if bare.StatusCode != http.StatusForbidden || sessionCookieSet(bare) || strings.Contains(barePage, "jhrec_") {
		t.Fatalf("post without token %d session %v %s", bare.StatusCode, sessionCookieSet(bare), barePage)
	}

	pageToken := accountFormCSRF(t, client, ts.URL)
	forged := postAccount(t, client, ts.URL, url.Values{"identifier": {"ada@csrf.test"}, "password": {"long-enough"}, "_csrf": {"not-the-token"}})
	forgedPage := readBody(forged)
	if forged.StatusCode != http.StatusForbidden || sessionCookieSet(forged) || strings.Contains(forgedPage, "jhrec_") {
		t.Fatalf("wrong token %d session %v %s", forged.StatusCode, sessionCookieSet(forged), forgedPage)
	}

	token := accountFormCSRF(t, client, ts.URL)
	ok := postAccount(t, client, ts.URL, url.Values{"identifier": {"ada@csrf.test"}, "password": {"long-enough"}, "_csrf": {token}})
	okPage := readBody(ok)
	recovery := between(okPage, `id="recovery-code"><code>`, "</code>")
	if ok.StatusCode != http.StatusOK || !sessionCookieSet(ok) || !strings.HasPrefix(recovery, "jhrec_") {
		t.Fatalf("signup with token %d session %v %s", ok.StatusCode, sessionCookieSet(ok), okPage)
	}
	if pageToken == "" {
		t.Fatal("page token empty")
	}
}

func postAccount(t *testing.T, client *http.Client, base string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/oauth/account", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func between(page, start, end string) string {
	i := strings.Index(page, start)
	if i < 0 {
		return ""
	}
	rest := page[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func TestMCPProductGatesAndSkills(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"gateada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find","apply","outreach"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true,"email":true}`)

	started := mcpToolText(t, ts.URL, access, session, 4, "get_started", `{}`)
	if !strings.Contains(started, `"onboarded": false`) && !strings.Contains(started, `"onboarded":false`) {
		t.Fatalf("onboarded %s", started)
	}

	first := toolJSON(t, mcpToolText(t, ts.URL, access, session, 5, "route_ask", `{"text":"get started"}`))
	if first["enter_loop"] != true || first["lane"] != "find" || !jsonListHas(first["skills_now"], "job-discovery") {
		t.Fatalf("get started %#v", first)
	}
	if first["missing_field"] != "full_name" {
		t.Fatalf("first gap %#v", first)
	}
	skill := mcpToolText(t, ts.URL, access, session, 6, "read_skill", `{"skill":"job-discovery"}`)
	if !strings.Contains(skill, "Never Easy Apply") {
		t.Fatalf("find skill %s", skill)
	}

	nextGap := []struct{ text, field string }{
		{"Jane Doe", "title"},
		{"Engineer", "location"},
	}
	for i, step := range nextGap {
		got := toolJSON(t, mcpToolText(t, ts.URL, access, session, 7+i, "route_ask", `{"text":"`+step.text+`"}`))
		if got["enter_loop"] != false || got["missing_field"] != step.field || jsonListHas(got["skills_now"], "job-discovery") {
			t.Fatalf("gap %s %#v", step.text, got)
		}
		if skills, ok := got["skills_now"].([]any); ok && len(skills) != 0 {
			t.Fatalf("next gap loaded skills %#v", got)
		}
	}
	place := toolJSON(t, mcpToolText(t, ts.URL, access, session, 9, "route_ask", `{"text":"Berlin"}`))
	if place["missing_field"] != "brief:how_many" {
		t.Fatalf("brief %#v", place)
	}
	just := toolJSON(t, mcpToolText(t, ts.URL, access, session, 10, "route_ask", `{"text":"3 just this run"}`))
	if just["saved"] != "just_this_run" || just["enter_loop"] != true {
		t.Fatalf("just this run %#v", just)
	}
	profile := mcpToolText(t, ts.URL, access, session, 11, "get_candidate", `{}`)
	if strings.Contains(profile, "max_shortlist_per_cycle") || strings.Contains(profile, "just this run") {
		t.Fatalf("run value landed on the profile %s", profile)
	}

	findLoop := mcpToolText(t, ts.URL, access, session, 12, "start_loop", `{"lane":"find"}`)
	if strings.Contains(findLoop, "job-apply") || strings.Contains(findLoop, "job-outreach") {
		t.Fatalf("find loaded other lanes %s", findLoop)
	}
	if !strings.Contains(findLoop, "job-discovery") || !strings.Contains(findLoop, `"max_shortlist_per_cycle": 3`) && !strings.Contains(findLoop, `"max_shortlist_per_cycle":3`) {
		t.Fatalf("find loop %s", findLoop)
	}

	applyStop, applyErr := mcpToolResult(t, ts.URL, access, session, 13, "start_loop", `{"lane":"apply"}`)
	applyJSON := toolJSON(t, applyStop)
	if !applyErr || applyJSON["missing_field"] != "email" {
		t.Fatalf("apply gate %v %#v", applyErr, applyJSON)
	}
	emailGap := toolJSON(t, mcpToolText(t, ts.URL, access, session, 14, "route_ask", `{"text":"ada@lovelace.test"}`))
	if emailGap["missing_field"] != "resume" || emailGap["upload_url"] == "" {
		t.Fatalf("resume gap %#v", emailGap)
	}
	uploadURL, _ := emailGap["upload_url"].(string)
	reject := putRaw(t, uploadURL, "text/plain", "not a pdf")
	if reject.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("non-pdf %d %s", reject.StatusCode, readBody(reject))
	}
	reject.Body.Close()
	stored := putRaw(t, uploadURL, "application/pdf", "%PDF-1.4 resume")
	storedBody := readBody(stored)
	if stored.StatusCode != http.StatusOK || !strings.Contains(storedBody, `"ok":true`) && !strings.Contains(storedBody, `"ok": true`) {
		t.Fatalf("pdf %d %s", stored.StatusCode, storedBody)
	}
	spent := putRaw(t, uploadURL, "application/pdf", "%PDF-1.4 resume")
	if spent.StatusCode == http.StatusOK {
		t.Fatalf("upload url was reused %s", readBody(spent))
	}
	spent.Body.Close()

	for _, lane := range []string{"apply", "outreach"} {
		text := mcpToolText(t, ts.URL, access, session, 15, "start_loop", `{"lane":"`+lane+`"}`)
		if strings.Contains(text, "missing_field") {
			t.Fatalf("%s still gated %s", lane, text)
		}
	}
}

func TestMCPProductPrep(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"prepada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate/resume", "application/pdf", "%PDF-1.4 resume", csrf)
	res.Body.Close()
	created := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Acme","title":"Engineer","status":"interview","description":"Required experience building reliable services for the posting. The team wants someone who has shipped production systems.","pay":"180000 USD"}`, csrf)
	if created.StatusCode != 201 {
		t.Fatalf("job %d %s", created.StatusCode, readBody(created))
	}
	var job struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	_ = json.Unmarshal([]byte(readBody(created)), &job)
	empty := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"EmptyCo","title":"Engineer","status":"interview"}`, csrf)
	if empty.StatusCode != 201 {
		t.Fatalf("empty job %d %s", empty.StatusCode, readBody(empty))
	}
	empty.Body.Close()

	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	body := mcpToolText(t, ts.URL, access, session, 2, "read_skill", `{"skill":"interview-prep"}`)
	if !strings.Contains(body, "at most six") || !strings.Contains(body, "Do not draft a counteroffer") {
		t.Fatalf("prep skill %s", body)
	}
	for _, phrase := range []string{"prep me EmptyCo", "interview me EmptyCo"} {
		got := toolJSON(t, mcpToolText(t, ts.URL, access, session, 3, "route_ask", `{"text":"`+phrase+`"}`))
		if got["enter_loop"] != false || !jsonListHas(got["skills_now"], "interview-prep") || jsonListHas(got["skills_now"], "job-discovery") || jsonListHas(got["skills_now"], "job-apply") || jsonListHas(got["skills_now"], "job-outreach") {
			t.Fatalf("%s %#v", phrase, got)
		}
	}
	body = mcpToolText(t, ts.URL, access, session, 4, "read_skill", `{"skill":"interview-prep"}`)
	if !strings.Contains(body, "at most six") || !strings.Contains(body, "Do not draft a counteroffer") || strings.Contains(body, "job-apply") {
		t.Fatalf("prep skill %s", body)
	}
	blocked := toolJSON(t, mcpToolText(t, ts.URL, access, session, 4, "route_ask", `{"text":"prep me EmptyCo"}`))
	prep, _ := blocked["prep"].(map[string]any)
	if !strings.Contains(strAny(prep["blocked"])+strAny(blocked["instruction"]), "posting text") {
		t.Fatalf("missing posting %#v", blocked)
	}
	asked := toolJSON(t, mcpToolText(t, ts.URL, access, session, 5, "route_ask", `{"text":"prep me Acme"}`))
	if !strings.Contains(strAny(asked["question"]), "screen") {
		t.Fatalf("round question %#v", asked)
	}
	screen := toolJSON(t, mcpToolText(t, ts.URL, access, session, 6, "route_ask", `{"text":"screen"}`))
	pack, _ := screen["prep"].(map[string]any)
	excerpts, _ := pack["excerpts"].([]any)
	if pack["round"] != "screen" || len(excerpts) == 0 {
		t.Fatalf("pack %#v", screen)
	}
	debrief := toolJSON(t, mcpToolText(t, ts.URL, access, session, 7, "route_ask", `{"text":"debrief: strong on the stored posting"}`))
	if debrief["saved"] != "debrief" {
		t.Fatalf("debrief %#v", debrief)
	}
	draft := toolJSON(t, mcpToolText(t, ts.URL, access, session, 8, "route_ask", `{"text":"draft: thanks for the conversation"}`))
	if draft["saved"] != "draft" {
		t.Fatalf("draft %#v", draft)
	}
	failed := toolJSON(t, mcpToolText(t, ts.URL, access, session, 9, "route_ask", `{"text":"send failed"}`))
	if failed["sent"] != false {
		t.Fatalf("failed send %#v", failed)
	}
	left := mcpToolText(t, ts.URL, access, session, 10, "get_job", `{"id":"`+job.Job.ID+`"}`)
	if !strings.Contains(left, "thanks for the conversation") || !strings.Contains(left, "strong on the stored posting") {
		t.Fatalf("draft left %s", left)
	}
	early := toolJSON(t, mcpToolText(t, ts.URL, access, session, 11, "route_ask", `{"text":"sent"}`))
	if early["sent"] == true {
		t.Fatalf("sent before authorize %#v", early)
	}
	auth := toolJSON(t, mcpToolText(t, ts.URL, access, session, 12, "route_ask", `{"text":"send the draft"}`))
	if auth["authorized"] != true || auth["sent"] == true || !strings.Contains(strAny(auth["instruction"]), "PDF") {
		t.Fatalf("authorize %#v", auth)
	}
	sent := toolJSON(t, mcpToolText(t, ts.URL, access, session, 13, "route_ask", `{"text":"sent"}`))
	if sent["sent"] != true {
		t.Fatalf("sent %#v", sent)
	}
	cleared := mcpToolText(t, ts.URL, access, session, 12, "get_job", `{"id":"`+job.Job.ID+`"}`)
	if strings.Contains(cleared, "thanks for the conversation") || !strings.Contains(cleared, `"round": "screen"`) && !strings.Contains(cleared, `"round":"screen"`) {
		t.Fatalf("cleared %s", cleared)
	}
	offer := toolJSON(t, mcpToolText(t, ts.URL, access, session, 13, "route_ask", `{"text":"prep me Acme offer"}`))
	offerPack, _ := offer["prep"].(map[string]any)
	if !strings.Contains(strAny(offerPack["offer"])+strAny(offer["instruction"]), "Do not draft a counteroffer") || !strings.Contains(strAny(offerPack["offer"]), "180000") {
		t.Fatalf("offer %#v", offer)
	}
}

func TestMCPProductBriefAndJoin(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"briefada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate/resume", "application/pdf", "%PDF-1.4 resume", csrf)
	res.Body.Close()

	ids := map[string]string{}
	for _, spec := range []struct{ key, company, title string }{
		{"motion", "MotionCo", "Engineer"},
		{"passed", "PassedCo", "Engineer"},
		{"closed", "ClosedCo", "Engineer"},
		{"blocked", "BlockedCo", "Engineer"},
		{"waiting", "WaitingCo", "Engineer"},
		{"chat", "ChatCo", "Engineer"},
		{"interview", "InterviewCo", "Engineer"},
		{"offer", "OfferCo", "Engineer"},
		{"paused", "PausedCo", "Engineer"},
	} {
		created := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"`+spec.company+`","title":"`+spec.title+`","status":"discovered"}`, csrf)
		body := readBody(created)
		if created.StatusCode != 201 {
			t.Fatalf("create %s %d %s", spec.key, created.StatusCode, body)
		}
		var job struct {
			Job struct {
				ID string `json:"id"`
			} `json:"job"`
		}
		_ = json.Unmarshal([]byte(body), &job)
		ids[spec.key] = job.Job.ID
	}
	walk(t, client, ts.URL, csrf, ids["passed"], "skipped")
	walk(t, client, ts.URL, csrf, ids["closed"], "rejected")
	walk(t, client, ts.URL, csrf, ids["blocked"], "apply_ready", "apply_blocked")
	notes := patchJSON(t, client, ts.URL+"/api/jobs/"+ids["blocked"], `{"notes":"work auth"}`, csrf)
	if notes.StatusCode != 200 {
		t.Fatalf("notes %d %s", notes.StatusCode, readBody(notes))
	}
	notes.Body.Close()
	walk(t, client, ts.URL, csrf, ids["waiting"], "apply_ready", "applied", "outreach_ready", "outreaching", "waiting")
	walk(t, client, ts.URL, csrf, ids["chat"], "apply_ready", "applied", "outreach_ready", "outreaching", "waiting", "chatting")
	walk(t, client, ts.URL, csrf, ids["interview"], "apply_ready", "applied", "outreach_ready", "outreaching", "waiting", "interview")
	walk(t, client, ts.URL, csrf, ids["offer"], "apply_ready", "applied", "outreach_ready", "outreaching", "waiting", "interview", "offer")
	pause := postJSON(t, client, ts.URL+"/api/jobs/"+ids["paused"]+"/pause", `{"reason":"later"}`, csrf)
	if pause.StatusCode != 200 {
		t.Fatalf("pause %d %s", pause.StatusCode, readBody(pause))
	}
	pause.Body.Close()

	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find","apply","outreach"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true,"email":true}`)
	first := mcpToolText(t, ts.URL, access, session, 4, "start_loop", `{"lane":"find"}`)
	var started struct {
		LoopID string `json:"loop_id"`
	}
	if err := json.Unmarshal([]byte(first), &started); err != nil || started.LoopID == "" {
		t.Fatalf("start %s", first)
	}
	access2, session2 := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access2, session2, 2, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access2, session2, 3, "report_capabilities", `{"browser":true,"email":false}`)
	second := mcpToolText(t, ts.URL, access2, session2, 4, "start_loop", `{"lane":"find"}`)
	joined := toolJSON(t, second)
	if joined["joined"] != true || joined["loop_id"] != started.LoopID {
		t.Fatalf("join %#v", joined)
	}

	briefText := mcpToolText(t, ts.URL, access, session, 5, "get_started", `{}`)
	var startedBrief struct {
		Brief struct {
			InMotion    int    `json:"in_motion"`
			NeedsYou    int    `json:"needs_you"`
			Waiting     int    `json:"waiting"`
			Passed      int    `json:"passed"`
			Closed      int    `json:"closed"`
			Paused      int    `json:"paused"`
			Omitted     int    `json:"omitted"`
			RunningLine string `json:"running_line"`
			Rows        []struct {
				Company string `json:"company"`
				Status  string `json:"status"`
				Step    string `json:"step"`
			} `json:"rows"`
		} `json:"brief"`
	}
	if err := json.Unmarshal([]byte(briefText), &startedBrief); err != nil {
		t.Fatalf("brief %v %s", err, briefText)
	}
	b := startedBrief.Brief
	if b.InMotion != 1 || b.NeedsYou != 4 || b.Waiting != 1 || b.Passed != 1 || b.Closed != 1 || b.Paused != 1 || b.Omitted != 0 {
		t.Fatalf("counts %#v", b)
	}
	if !strings.Contains(b.RunningLine, "find is running") {
		t.Fatalf("running %q", b.RunningLine)
	}
	wantRows := []string{"offer", "interview", "apply_blocked", "chatting"}
	if len(b.Rows) != len(wantRows) {
		t.Fatalf("rows %#v", b.Rows)
	}
	for i, status := range wantRows {
		if b.Rows[i].Status != status {
			t.Fatalf("row %d %#v", i, b.Rows[i])
		}
	}
	if b.Rows[0].Step != "Walk through the terms stored on the job. If none are stored, ask the person to paste the offer" {
		t.Fatalf("offer step %q", b.Rows[0].Step)
	}

	_ = mcpToolText(t, ts.URL, access, session, 6, "next_loop", `{"loop_id":"`+started.LoopID+`","status":"done","memory_report":{"nothing_new":true,"reason":"done"}}`)
	ended := mcpToolText(t, ts.URL, access, session, 7, "end_loop", `{"loop_id":"`+started.LoopID+`"}`)
	var finish struct {
		Nudge struct {
			Speak    []string `json:"speak"`
			Prompt   string   `json:"prompt"`
			NeedsYou *struct {
				Status string `json:"status"`
			} `json:"needs_you"`
		} `json:"nudge"`
	}
	if err := json.Unmarshal([]byte(ended), &finish); err != nil {
		t.Fatalf("end %v %s", err, ended)
	}
	if len(finish.Nudge.Speak) != 2 || finish.Nudge.NeedsYou == nil || finish.Nudge.NeedsYou.Status != "offer" {
		t.Fatalf("nudge %#v %s", finish.Nudge, ended)
	}
	if !strings.Contains(finish.Nudge.Speak[0], "OfferCo") || !strings.Contains(finish.Nudge.Speak[1], "apply") {
		t.Fatalf("speak %#v", finish.Nudge.Speak)
	}
	if !strings.Contains(finish.Nudge.Prompt, finish.Nudge.Speak[0]) {
		t.Fatalf("prompt %s", finish.Nudge.Prompt)
	}
}

func walk(t *testing.T, client *http.Client, base, csrf, id string, statuses ...string) {
	t.Helper()
	for _, status := range statuses {
		body := `{"status":"` + status + `"}`
		if status == "rejected" {
			body = `{"status":"rejected","rejection":{"by":"company"}}`
		}
		res := patchJSON(t, client, base+"/api/jobs/"+id, body, csrf)
		if res.StatusCode != 200 {
			t.Fatalf("walk %s -> %s: %d %s", id, status, res.StatusCode, readBody(res))
		}
		res.Body.Close()
	}
}

func putRaw(t *testing.T, url, contentType, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func toolJSON(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("json %v %s", err, text)
	}
	return out
}

func TestOutreachSendGateBeforeRecord(t *testing.T) {
	ts, blobs := testServerParts(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"sendada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	meRes, err := client.Get(ts.URL + "/api/auth/me")
	if err != nil {
		t.Fatal(err)
	}
	var me struct {
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal([]byte(readBody(meRes)), &me); err != nil || me.AccountID == "" {
		t.Fatalf("me %v %#v", err, me)
	}
	created := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Acme","title":"Engineer","status":"interview","description":"Required experience building reliable services for the posting. The team wants someone who has shipped production systems."}`, csrf)
	if created.StatusCode != 201 {
		t.Fatalf("job %d %s", created.StatusCode, readBody(created))
	}
	var job struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	_ = json.Unmarshal([]byte(readBody(created)), &job)
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	prepToDraft(t, ts.URL, access, session, "prep me Acme")

	refused := toolJSON(t, mcpToolText(t, ts.URL, access, session, 20, "route_ask", `{"text":"send the draft"}`))
	if refused["authorized"] == true || refused["sent"] == true || refused["missing_field"] != "resume" {
		t.Fatalf("resume gate %#v", refused)
	}
	sent := toolJSON(t, mcpToolText(t, ts.URL, access, session, 21, "route_ask", `{"text":"sent"}`))
	if sent["sent"] == true {
		t.Fatalf("sent without resume %#v", sent)
	}
	recorded := toolJSON(t, mcpToolText(t, ts.URL, access, session, 22, "save_prep", `{"job_id":"`+job.Job.ID+`","send":"success"}`))
	if recorded["sent"] == true {
		t.Fatalf("save_prep recorded a send %#v", recorded)
	}
	events := mcpToolText(t, ts.URL, access, session, 23, "list_events", `{"job_id":"`+job.Job.ID+`"}`)
	if strings.Contains(events, "outreach.send") {
		t.Fatalf("send recorded without a resume %s", events)
	}
	left := mcpToolText(t, ts.URL, access, session, 24, "get_job", `{"id":"`+job.Job.ID+`"}`)
	if !strings.Contains(left, "thanks for the conversation") {
		t.Fatalf("draft cleared %s", left)
	}

	if err := blobs.Put(context.Background(), me.AccountID, candidateKey, []byte("name: Ada Lovelace\ntitles:\n  - Engineer\nlocations:\n  - Remote\n"), "text/yaml", "candidate.yaml"); err != nil {
		t.Fatal(err)
	}
	noEmail := toolJSON(t, mcpToolText(t, ts.URL, access, session, 25, "route_ask", `{"text":"send the draft"}`))
	if noEmail["authorized"] == true || noEmail["sent"] == true || noEmail["missing_field"] != "email" {
		t.Fatalf("email gate %#v", noEmail)
	}
	sent = toolJSON(t, mcpToolText(t, ts.URL, access, session, 26, "route_ask", `{"text":"sent"}`))
	if sent["sent"] == true {
		t.Fatalf("sent without email %#v", sent)
	}
	events = mcpToolText(t, ts.URL, access, session, 27, "list_events", `{"job_id":"`+job.Job.ID+`"}`)
	if strings.Contains(events, "outreach.send") {
		t.Fatalf("send recorded without an email %s", events)
	}
}

func TestAmbiguousPrepAsks(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"askada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	desc := "Required experience building reliable services for the posting. The team wants someone who has shipped production systems."
	first := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Acme","title":"Engineer","status":"interview","description":"`+desc+`"}`, csrf)
	if first.StatusCode != 201 {
		t.Fatalf("engineer %d %s", first.StatusCode, readBody(first))
	}
	var engineer struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	_ = json.Unmarshal([]byte(readBody(first)), &engineer)
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	only := toolJSON(t, mcpToolText(t, ts.URL, access, session, 2, "route_ask", `{"text":"prep me"}`))
	pack, _ := only["prep"].(map[string]any)
	if strAny(pack["job_id"]) != engineer.Job.ID || !strings.Contains(strAny(only["question"]), "screen") {
		t.Fatalf("single active job %#v", only)
	}
	screen := toolJSON(t, mcpToolText(t, ts.URL, access, session, 3, "route_ask", `{"text":"screen"}`))
	if screen["ask_user"] == true {
		t.Fatalf("round %#v", screen)
	}
	second := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Acme","title":"Manager","status":"interview","description":"`+desc+`"}`, csrf)
	if second.StatusCode != 201 {
		t.Fatalf("manager %d %s", second.StatusCode, readBody(second))
	}
	second.Body.Close()
	asked := toolJSON(t, mcpToolText(t, ts.URL, access, session, 4, "route_ask", `{"text":"prep me Acme"}`))
	question := strAny(asked["question"])
	askedPack, _ := asked["prep"].(map[string]any)
	if strAny(askedPack["job_id"]) != "" || !strings.Contains(question, "Engineer") || !strings.Contains(question, "Manager") || !strings.Contains(question, "Which posting") {
		t.Fatalf("ambiguous prep %#v", asked)
	}
}

func prepToDraft(t *testing.T, base, access, session, text string) {
	t.Helper()
	asked := toolJSON(t, mcpToolText(t, base, access, session, 5, "route_ask", `{"text":"`+text+`"}`))
	if !strings.Contains(strAny(asked["question"]), "screen") {
		t.Fatalf("round %#v", asked)
	}
	screen := toolJSON(t, mcpToolText(t, base, access, session, 6, "route_ask", `{"text":"screen"}`))
	pack, _ := screen["prep"].(map[string]any)
	if pack["round"] != "screen" {
		t.Fatalf("screen %#v", screen)
	}
	draft := toolJSON(t, mcpToolText(t, base, access, session, 7, "route_ask", `{"text":"draft: thanks for the conversation"}`))
	if draft["saved"] != "draft" {
		t.Fatalf("draft %#v", draft)
	}
}

func jsonListHas(value any, want string) bool {
	items, _ := value.([]any)
	for _, item := range items {
		if strAny(item) == want {
			return true
		}
	}
	return false
}
