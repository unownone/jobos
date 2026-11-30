package httpapi

import (
	"encoding/json"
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
	if _, ok := reloaded.Flow.Client(clientID); !ok {
		t.Fatalf("client %s missing after load", clientID)
	}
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
