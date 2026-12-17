package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/store"
)

func TestJobCardIncludesDecisionFields(t *testing.T) {
	score := 4.0
	card := jobCard(store.Job{
		ID: "acme-eng", Company: "Acme", Title: "Engineer",
		PostedAt: "2026-11-20T00:00:00Z", ATS: "lever", Pay: "100-200 USD",
		ApplyKind: "ats", Score: &score, Description: "secret jd",
		ApplyPacket: []byte(`{"url":"https://jobs.lever.co/acme/1"}`),
	})
	if card.PostedAt != "2026-11-20T00:00:00Z" || card.ATS != "lever" || card.Pay != "100-200 USD" || card.ApplyKind != "ats" || card.Score == nil || *card.Score != 4 {
		t.Fatalf("%#v", card)
	}
	if card.Description != "" || len(card.ApplyPacket) != 0 {
		t.Fatal("card leaked description or packet")
	}
}

func TestMCPCreateJobPersistsDecisionAndListSortsPostedAt(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"fieldbot","password":"long-enough"}`, "")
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

	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	lanes := mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find","apply"]}`)
	if !strings.Contains(lanes, "find") {
		t.Fatal(lanes)
	}
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true,"email":false}`)

	created := mcpToolText(t, ts.URL, access, session, 4, "create_job", `{
		"company":"Acme","title":"Backend engineer","location":"Remote",
		"url":"https://jobs.lever.co/acme/new","apply_url":"https://jobs.lever.co/acme/new/apply",
		"posted_at":"2026-11-20T00:00:00Z","pay":"120000-150000 USD","ats":"lever","req_id":"BE-9",
		"remote":"remote","apply_kind":"ats","description":"Build the API.","expectations":"Go",
		"notes":"named company","sources":["lever"],
		"research":{"date_quality":"employer_publish","workplace":"remote","employment_type":"Full-time","salary_present":true},
		"apply_packet":{"url":"https://jobs.lever.co/acme/new/apply","listing_url":"https://jobs.lever.co/acme/new","ats":"lever","req_id":"BE-9","deadline":""}
	}`)
	var createdBody map[string]any
	if err := json.Unmarshal([]byte(created), &createdBody); err != nil {
		t.Fatal(err)
	}
	job, _ := createdBody["job"].(map[string]any)
	if job["posted_at"] != "2026-11-20T00:00:00Z" {
		t.Fatalf("posted_at %s", created)
	}
	research, _ := job["research"].(map[string]any)
	if research["date_quality"] != "employer_publish" {
		t.Fatalf("research %s", created)
	}
	if job["pay"] != "120000-150000 USD" || job["ats"] != "lever" || job["req_id"] != "BE-9" || job["remote"] != "remote" || job["apply_kind"] != "ats" {
		t.Fatalf("fields %s", created)
	}
	if job["description"] != "Build the API." || job["expectations"] != "Go" || job["notes"] != "named company" {
		t.Fatalf("text %s", created)
	}
	packet, _ := job["apply_packet"].(map[string]any)
	if packet["url"] != "https://jobs.lever.co/acme/new/apply" || packet["ats"] != "lever" {
		t.Fatalf("packet %s", created)
	}

	_ = mcpToolText(t, ts.URL, access, session, 5, "create_job", `{
		"company":"Older Co","title":"Backend engineer","location":"Remote",
		"apply_url":"https://jobs.ashbyhq.com/older/1","posted_at":"2026-10-01T00:00:00Z",
		"research":{"date_quality":"employer_publish"}
	}`)
	_ = mcpToolText(t, ts.URL, access, session, 6, "create_job", `{
		"company":"Undated Co","title":"Backend engineer","location":"Remote",
		"apply_url":"https://remotive.com/remote-jobs/undated",
		"research":{"date_quality":"board_publication","board_published_at":"2026-11-29T00:00:00Z"}
	}`)

	listed := mcpToolText(t, ts.URL, access, session, 7, "list_jobs", `{"sort":"posted_at","dir":"desc"}`)
	var listBody struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(listed), &listBody); err != nil {
		t.Fatalf("list %v %s", err, listed)
	}
	if len(listBody.Jobs) != 3 {
		t.Fatalf("count %s", listed)
	}
	var companies []string
	for _, row := range listBody.Jobs {
		companies = append(companies, row["company"].(string))
		if _, ok := row["posted_at"]; row["company"] == "Undated Co" && ok && row["posted_at"] != "" {
			t.Fatalf("undated card %v", row)
		}
		if _, leaked := row["apply_packet"]; leaked {
			t.Fatalf("card leaked packet %v", row)
		}
		if _, leaked := row["description"]; leaked {
			t.Fatalf("card leaked description %v", row)
		}
	}
	if strings.Join(companies, ",") != "Acme,Older Co,Undated Co" {
		t.Fatalf("order %v", companies)
	}
	first := listBody.Jobs[0]
	if first["posted_at"] != "2026-11-20T00:00:00Z" || first["ats"] != "lever" || first["pay"] != "120000-150000 USD" || first["apply_kind"] != "ats" {
		t.Fatalf("card %v", first)
	}

	updated := mcpToolText(t, ts.URL, access, session, 8, "update_job", `{
		"id":"`+first["id"].(string)+`","lane":"find",
		"research":{"date_quality":"employer_publish","workplace":"remote","employment_type":"Full-time","salary_present":true,"team":"api"},
		"apply_packet":{"url":"https://jobs.lever.co/acme/new/apply","ats":"lever","deadline":"2026-12-15"}
	}`)
	if !strings.Contains(updated, `"team":"api"`) && !strings.Contains(updated, `"team": "api"`) {
		t.Fatalf("update research %s", updated)
	}
	if !strings.Contains(updated, "2026-12-15") {
		t.Fatalf("update deadline %s", updated)
	}
}

func TestMCPCreateJobDedupesOnApplyPacketURL(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"dedupebot","password":"long-enough"}`, "")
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

	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true,"email":false}`)

	const applyURL = "https://jobs.lever.co/acme/repeat/apply"
	created := mcpToolText(t, ts.URL, access, session, 4, "create_job", `{
		"company":"Acme","title":"Backend engineer","location":"Remote",
		"apply_packet":{"url":"`+applyURL+`","ats":"lever"}
	}`)
	var createdBody map[string]any
	if err := json.Unmarshal([]byte(created), &createdBody); err != nil {
		t.Fatal(err)
	}
	if createdBody["status"] == "exists" {
		t.Fatalf("first create should be new: %s", created)
	}
	first, _ := createdBody["job"].(map[string]any)
	if first["apply_url"] != applyURL {
		t.Fatalf("stored apply_url %s", created)
	}
	firstID, _ := first["id"].(string)
	if firstID == "" {
		t.Fatalf("missing id %s", created)
	}

	again := mcpToolText(t, ts.URL, access, session, 5, "create_job", `{
		"company":"Acme Robotics","title":"Platform engineer","location":"New York",
		"apply_packet":{"url":"`+applyURL+`","ats":"lever"}
	}`)
	var againBody map[string]any
	if err := json.Unmarshal([]byte(again), &againBody); err != nil {
		t.Fatal(err)
	}
	if againBody["status"] != "exists" {
		t.Fatalf("packet url should match existing apply url: %s", again)
	}
	dup, _ := againBody["job"].(map[string]any)
	if dup["id"] != firstID || dup["company"] != "Acme" {
		t.Fatalf("returned a new row %s", again)
	}
	if dup["apply_url"] != applyURL {
		t.Fatalf("existing apply_url %s", again)
	}

	listed := mcpToolText(t, ts.URL, access, session, 6, "list_jobs", `{}`)
	var listBody struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(listed), &listBody); err != nil {
		t.Fatalf("list %v %s", err, listed)
	}
	if len(listBody.Jobs) != 1 {
		t.Fatalf("duplicate row %s", listed)
	}
}

func TestMCPNormalizeHit(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"normbot","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %s", readBody(res))
	}
	res.Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, res.Header.Get("X-CSRF"))
	body := mcpToolText(t, ts.URL, access, session, 2, "normalize_hit", `{
		"source":"lever_posting",
		"raw":{"createdAt":1732924800000,"workplaceType":"on-site","applyUrl":"https://jobs.lever.co/acme/abc/apply"}
	}`)
	if !strings.Contains(body, `"date_quality": "employer_publish"`) && !strings.Contains(body, `"date_quality":"employer_publish"`) {
		t.Fatalf("normalize %s", body)
	}
	if !strings.Contains(body, `"posted_at"`) || strings.Contains(body, "1732924800000") {
		t.Fatalf("posted_at should be ISO, not the raw integer: %s", body)
	}
	unknown := mcpToolText(t, ts.URL, access, session, 3, "normalize_hit", `{"source":"glassdoor","raw":{"date":"2026-11-01T00:00:00Z"}}`)
	if !strings.Contains(unknown, `"date_quality": "unknown"`) && !strings.Contains(unknown, `"date_quality":"unknown"`) {
		t.Fatalf("unknown source %s", unknown)
	}
	if strings.Contains(unknown, "2026-11-01") {
		t.Fatalf("unknown source guessed a date %s", unknown)
	}
}

func TestMCPPostedAtOffsetSortsBeforeZ(t *testing.T) {
	if got, ok := canonicalPostedAt("2026-11-20T01:00:00+02:00"); !ok || got != "2026-11-19T23:00:00Z" {
		t.Fatalf("offset canonical %q ok=%v", got, ok)
	}
	if got, ok := canonicalPostedAt("2026-11-20T00:00:00Z"); !ok || got != "2026-11-20T00:00:00Z" {
		t.Fatalf("z canonical %q ok=%v", got, ok)
	}
	if got, ok := canonicalPostedAt(""); !ok || got != "" {
		t.Fatalf("empty %q ok=%v", got, ok)
	}
	if _, ok := canonicalPostedAt("not-a-date"); ok {
		t.Fatal("invalid posted_at should not be stored")
	}

	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"offsetbot","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %s", readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	if res.StatusCode != 200 {
		t.Fatalf("candidate %s", readBody(res))
	}
	res.Body.Close()

	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true}`)

	offset := mcpToolText(t, ts.URL, access, session, 4, "create_job", `{
		"company":"Offset Co","title":"Engineer","location":"Remote",
		"apply_url":"https://jobs.example/offset",
		"posted_at":"2026-11-20T01:00:00+02:00"
	}`)
	if !strings.Contains(offset, "2026-11-19T23:00:00Z") {
		t.Fatalf("stored offset %s", offset)
	}
	zulu := mcpToolText(t, ts.URL, access, session, 5, "create_job", `{
		"company":"Zulu Co","title":"Engineer","location":"Remote",
		"apply_url":"https://jobs.example/zulu",
		"posted_at":"2026-11-20T00:00:00Z"
	}`)
	if !strings.Contains(zulu, "2026-11-20T00:00:00Z") {
		t.Fatalf("stored z %s", zulu)
	}
	bad := mcpToolText(t, ts.URL, access, session, 6, "create_job", `{
		"company":"Bad Co","title":"Engineer","location":"Remote",
		"apply_url":"https://jobs.example/bad",
		"posted_at":"not-a-date"
	}`)
	var badBody map[string]any
	if err := json.Unmarshal([]byte(bad), &badBody); err != nil {
		t.Fatal(err)
	}
	badJob, _ := badBody["job"].(map[string]any)
	if posted, ok := badJob["posted_at"]; ok && posted != "" {
		t.Fatalf("invalid posted_at stored %s", bad)
	}

	listed := mcpToolText(t, ts.URL, access, session, 7, "list_jobs", `{"sort":"posted_at","dir":"desc"}`)
	var listBody struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(listed), &listBody); err != nil {
		t.Fatalf("list %v %s", err, listed)
	}
	var companies []string
	for _, row := range listBody.Jobs {
		companies = append(companies, row["company"].(string))
	}
	if strings.Join(companies, ",") != "Zulu Co,Offset Co,Bad Co" {
		t.Fatalf("order %v body %s", companies, listed)
	}

	updated := mcpToolText(t, ts.URL, access, session, 8, "update_job", `{
		"id":"`+badJob["id"].(string)+`","lane":"find",
		"posted_at":"2026-11-18T12:00:00+02:00"
	}`)
	if !strings.Contains(updated, "2026-11-18T10:00:00Z") {
		t.Fatalf("update offset %s", updated)
	}
}

func TestMCPExpiryAndAudit(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"expirybot","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	token, id := mcpOAuthSession(t, client, ts.URL, csrf)
	call := func(name, args string) string { return mcpToolText(t, ts.URL, token, id, 5, name, args) }
	call("set_session_lanes", `{"lanes":["find","apply"]}`)
	call("report_capabilities", `{"browser":true}`)
	created := call("create_job", `{"id":"old","company":"Acme","title":"QA","expires_at":"2005-01-01T10:00:00+02:00"}`)
	for _, want := range []string{"expired", "stale", "2005-01-01T08:00:00Z"} {
		if !strings.Contains(created, want) {
			t.Fatal(created)
		}
	}
	if _, bad := mcpToolResult(t, ts.URL, token, id, 6, "update_job", `{"lane":"find","id":"old","status":"discovered"}`); !bad {
		t.Fatal("reopened without evidence")
	}
	call("update_job", `{"lane":"find","id":"old","status":"discovered","expires_at":"2099-01-01T00:00:00Z"}`)
	if rows := call("list_jobs", "{}"); !strings.Contains(rows, "2099-01-01") || !strings.Contains(rows, "fresh") {
		t.Fatal(rows)
	}
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	for _, jobID := range []string{"closed", "live"} {
		call("create_job", `{"id":"`+jobID+`","company":"Example","title":"`+jobID+`","expires_at":"`+past+`"}`)
	}
	if digest := call("get_expiry_digest", "{}"); !strings.Contains(digest, "live") || !strings.Contains(digest, "closed") {
		t.Fatal(digest)
	}
	call("update_job", `{"lane":"find","id":"live","notes":"Checking employer site"}`)
	reopened := call("update_job", `{"lane":"find","id":"live","status":"discovered","verified_open":true,"notes":"Employer form is open"}`)
	if !strings.Contains(reopened, "verified") || !strings.Contains(reopened, "discovered") {
		t.Fatal(reopened)
	}
	call("update_job", `{"lane":"find","id":"closed","status":"closed_expired","notes":"Employer confirmed closure"}`)
	if _, bad := mcpToolResult(t, ts.URL, token, id, 7, "update_job", `{"lane":"find","id":"closed","status":"discovered","expires_at":"2099-01-01"}`); !bad {
		t.Fatal("reopened terminal job")
	}
	audit := call("list_events", "{}")
	if !strings.Contains(audit, "mcp.update_job") || !strings.Contains(audit, "Parity tester") || !strings.Contains(audit, id) {
		t.Fatal(audit)
	}
}
