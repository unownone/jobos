package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/unownone/jobos/server/internal/store"
)

func TestBoardTracking(t *testing.T) {
	runBoardFlow(t, store.NewMemory())
}

func TestBoardPostgresE2E(t *testing.T) {
	dsn := os.Getenv("JOBOS_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set JOBOS_TEST_POSTGRES to a disposable PostgreSQL server with CREATEDB")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	name := fmt.Sprintf("jobos_board_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name); err != nil {
			t.Error(err)
		}
	})
	testDSN := dsn + " dbname=" + name
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		u.Path = "/" + name
		testDSN = u.String()
	}
	parsed, err := pgx.ParseConfig(testDSN)
	if err != nil || parsed.Database != name {
		t.Fatal("cannot select isolated test database")
	}
	db, err := store.OpenPostgres(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	runBoardFlow(t, db)
}

func runBoardFlow(t *testing.T, db store.Store) {
	client, base, csrf := onboardServer(t, testServerWithStore(t, db))
	create := func(path, body string) string {
		r := postJSON(t, client, base+path, body, csrf)
		if r.StatusCode != 201 {
			t.Fatalf("%s: %d %s", path, r.StatusCode, readBody(r))
		}
		return readBody(r)
	}
	create("/api/job-tags", `{"name":"Open Source","value_type":"boolean","board":{"q":"alpha","status":"discovered"}}`)
	create("/api/job-tags", `{"name":"B","value_type":"boolean","board":{}}`)
	create("/api/job-tags", `{"name":"Team's 50%_list","value_type":"boolean","board":{"q":"beta","tag":"B","stopped":false,"status":"discovered"}}`)
	if _, _, _, err := db.ListJobs(context.Background(), store.JobFilter{AccountID: "another-account", Board: "Open Source"}); !errors.Is(err, store.ErrBoardNotFound) {
		t.Fatalf("unexpected cross-account lookup: %v", err)
	}
	create("/api/jobs", `{"id":"one","title":"Engineer","company":"Alpha"}`)
	create("/api/jobs", `{"id":"two","title":"Developer","company":"Beta"}`)
	r := putBody(t, client, base+"/api/jobs/two/tags", "application/json", `{"tags":[{"name":"Open Source","value_type":"boolean"},{"name":"B","value_type":"boolean"}]}`, csrf)
	if r.StatusCode != 200 {
		t.Fatal(readBody(r))
	}
	r.Body.Close()
	check := func(query string, want int) {
		r, err := client.Get(base + "/api/jobs?limit=1&board=" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var got struct {
			Matched int
			Jobs    []any
			Next    map[string][]string `json:"next_statuses"`
		}
		if err = json.NewDecoder(r.Body).Decode(&got); err != nil || got.Matched != want || len(got.Jobs) != 1 || len(got.Next) == 0 {
			t.Fatalf("%s: %+v %v", query, got, err)
		}
	}
	check("Open%20Source", 2)
	check("B", 1)
	check(url.QueryEscape("Team's 50%_list"), 1)
	check("Open%20Source&tag=B", 1)
	body := create("/api/people", `{"name":"Pat","job_id":"one","other_job_ids":["two"],"do_not_contact":true}`)
	var result struct{ Person struct{ ID string } }
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatal(err)
	}
	r, err := client.Get(base + "/api/people?job_id=two")
	if err != nil || !strings.Contains(readBody(r), "Pat") {
		t.Fatal("missing secondary link")
	}
	r = patchJSON(t, client, base+"/api/people/"+result.Person.ID, `{"other_job_ids":["missing"]}`, csrf)
	if r.StatusCode != 422 {
		t.Fatal(readBody(r))
	}
	r.Body.Close()
	r = patchJSON(t, client, base+"/api/people/"+result.Person.ID, `{"job_id":"two","other_job_ids":[]}`, csrf)
	if r.StatusCode != 200 || !strings.Contains(readBody(r), `"do_not_contact":true`) {
		t.Fatal("lost contact preferences")
	}
	access, session := mcpOAuthSession(t, client, base, csrf)
	call := func(id int, name, args string) string { return mcpToolText(t, base, access, session, id, name, args) }
	create("/api/job-tags", `{"name":"ordinary","value_type":"string"}`)
	for _, skill := range []string{"job-discovery", "job-apply", "job-outreach"} {
		text := call(11, "read_skill", `{"skill":"`+skill+`"}`)
		if !strings.Contains(text, "boards_only") || !strings.Contains(text, "list_jobs") || !strings.Contains(text, "manage_board") || (skill == "job-outreach" && !strings.Contains(text, "link_job_id")) {
			t.Fatal(text)
		}
	}
	defs := call(12, "list_job_tags", `{"boards_only":true}`)
	if strings.Contains(defs, "ordinary") || !strings.Contains(defs, "alpha") {
		t.Fatal(defs)
	}
	for offset, want := range []string{"one", "two"} {
		raw := call(13+offset, "list_jobs", fmt.Sprintf(`{"board":"Open Source","sort":"company","dir":"asc","limit":1,"offset":%d}`, offset))
		var got struct {
			Board   string
			Matched int
			Next    int `json:"next_offset"`
			Jobs    []store.Job
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Board != "Open Source" || got.Matched != 2 || len(got.Jobs) != 1 || got.Jobs[0].ID != want || got.Next != 1-offset {
			t.Fatalf("page %d: %s", offset, raw)
		}
	}
	literal := call(17, "list_jobs", `{"board":"Open Source","q":"%_"}`)
	var empty struct {
		Matched int
		Jobs    []store.Job
	}
	if err := json.Unmarshal([]byte(literal), &empty); err != nil || empty.Matched != 0 || empty.Jobs == nil || len(empty.Jobs) != 0 {
		t.Fatal(literal)
	}
	filtered := call(15, "list_jobs", `{"board":"Open Source","tag":"B","q":"beta","stopped":false}`)
	if !strings.Contains(filtered, "Beta") || strings.Contains(filtered, "Alpha") {
		t.Fatal(filtered)
	}
	for _, args := range []string{`{"board":"ordinary"}`, `{"board":"missing"}`, `{"board":"  "}`} {
		if text, failed := mcpToolResult(t, base, access, session, 16, "list_jobs", args); !failed || !strings.Contains(text, "board") {
			t.Fatal(text)
		}
	}
	r, err = client.Get(base + "/api/jobs?board=missing")
	if err != nil || r.StatusCode != 404 {
		t.Fatalf("missing board: %v %v", r, err)
	}
	r.Body.Close()
	call(2, "set_session_lanes", `{"lanes":["find"]}`)
	call(3, "report_capabilities", `{"browser":true,"email":false}`)
	preview := call(4, "update_job", `{"id":"one","lane":"find","status":"shortlisted","dry_run":true}`)
	if !strings.Contains(preview, "preview") {
		t.Fatal(preview)
	}
	check("Open%20Source", 2)
	saved := call(5, "update_job", `{"id":"one","lane":"find","status":"shortlisted"}`)
	if !strings.Contains(saved, "verified_status") {
		t.Fatal(saved)
	}
	check("Open%20Source", 1)
	runMCPBoardWrites(t, base, access, session)
}

func TestBoardCatalog(t *testing.T) {
	tools := advertisedTools("board")
	if len(tools) >= len(toolCatalog())/2 {
		t.Fatal("board catalog should stay small")
	}
	names := map[any]bool{}
	for _, tool := range tools {
		names[tool["name"]] = true
	}
	if !names["get_controllers"] || !names["report_worker"] || !names["get_focus"] || !names["record_activity"] || !names["get_resume"] || !names["put_resume"] || !names["manage_board"] || !names["read_skill"] || !names["update_job"] || !names["list_people"] || names["vacuum"] {
		t.Fatal(names)
	}
}

// Every action after onboarding and OAuth goes through the advertised MCP tools.
func runMCPBoardWrites(t *testing.T, base, access, session string) {
	t.Helper()
	id := 40
	call := func(name, args string) string {
		id++
		return mcpToolText(t, base, access, session, id, name, args)
	}
	reject := func(name, args string) {
		id++
		if text, failed := mcpToolResult(t, base, access, session, id, name, args); !failed {
			t.Fatalf("accepted %s %s: %s", name, args, text)
		}
	}
	call("create_job", `{"id":"three","company":"Cedar","title":"Designer"}`)
	reject("record_activity", `{"job_id":"three","kind":"sent"}`)
	reject("record_activity", `{"job_id":"three","kind":"draft","note":"premature"}`)
	reject("record_activity", `{"kind":"timing","first":9,"next":5}`)
	reject("record_activity", `{"job_id":"three","kind":"sent","url":"javascript:alert(1)"}`)
	call("record_activity", `{"job_id":"three","kind":"route","url":"https://example.org/role","record_id":"ref-3"}`)
	if got := call("get_focus", `{"job_id":"three"}`); !strings.Contains(got, "https://example.org/role") || !strings.Contains(got, "ref-3") {
		t.Fatal(got)
	}
	call("define_job_tag", `{"name":"pay_unconfirmed","value_type":"boolean"}`)
	for _, value := range []string{"true", "false", "null"} {
		call("set_job_tags", `{"lane":"find","id":"three","tags":[{"name":"pay_unconfirmed","value_type":"boolean","value":`+value+`}]}`)
		raw := call("get_job", `{"id":"three"}`)
		var got struct {
			Job struct {
				Tags []struct {
					Name  string
					Value json.RawMessage
				}
			}
		}
		if json.Unmarshal([]byte(raw), &got) != nil || len(got.Job.Tags) != 1 || got.Job.Tags[0].Name != "pay_unconfirmed" || string(got.Job.Tags[0].Value) != value {
			t.Fatal(raw)
		}
	}
	reject("set_job_tags", `{"lane":"find","id":"three","tags":[{"name":"pay_unconfirmed","value_type":"boolean","value":"false"}]}`)
	call("set_job_tags", `{"lane":"find","id":"three","tags":[]}`)
	if raw := call("get_job", `{"id":"three"}`); strings.Contains(raw, "pay_unconfirmed") {
		t.Fatal(raw)
	}

	call("manage_board", `{"action":"save","name":"Design","q":"Cedar","status":"discovered","stopped":false}`)
	call("manage_board", `{"action":"save","name":"Manual"}`)
	reject("manage_board", `{"action":"save","name":"Design"}`)
	reject("manage_board", `{"action":"pin","name":"ordinary","job_id":"three"}`)
	call("manage_board", `{"action":"pin","name":"Manual","job_id":"three"}`)
	call("manage_board", `{"action":"pin","name":"Design","job_id":"three"}`)
	verifyPin := func(name string, want bool) {
		raw := call("manage_board", fmt.Sprintf(`{"action":"unpin","name":%q,"job_id":"three"}`, name))
		var result struct {
			Member *bool
			Pinned bool
		}
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Member == nil || *result.Member != want || result.Pinned {
			t.Fatal(raw)
		}
	}
	verifyPin("Design", true)
	raw := call("list_jobs", `{"board":"Manual","lane":"find"}`)
	if !strings.Contains(raw, "Cedar") || !strings.Contains(raw, "shortlisted") {
		t.Fatal(raw)
	}
	verifyPin("Manual", false)
	call("manage_board", `{"action":"save","name":"Design","replace":true,"tag":"B"}`)
	raw = call("list_jobs", `{"board":"Design"}`)
	if strings.Contains(raw, "Cedar") || !strings.Contains(raw, "Beta") {
		t.Fatal(raw)
	}
	raw = call("create_person", `{"name":"Sam","job_id":"three","other_job_ids":["one"],"do_not_contact":true,"linkedin_url":"https://example.org/sam","notes":"shared"}`)
	var result struct{ Person store.Person }
	if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Person.ID == "" || !result.Person.DoNotContact || result.Person.LinkedinURL == "" {
		t.Fatal(raw)
	}
	prefix := `{"id":"` + result.Person.ID + `",`
	reject("update_person", prefix+`"link_job_id":"missing"}`)
	call("update_person", prefix+`"link_job_id":"two"}`)
	call("update_person", prefix+`"link_job_id":"two"}`)
	raw = call("update_person", prefix+`"unlink_job_id":"three","notes":"","company":"Blue"}`)
	var edit struct{ Person store.Person }
	if err := json.Unmarshal([]byte(raw), &edit); err != nil || edit.Person.JobID != "one" || len(edit.Person.OtherJobIDs) != 1 || edit.Person.OtherJobIDs[0] != "two" || !edit.Person.DoNotContact || edit.Person.Notes != "" {
		t.Fatal(raw)
	}
	if strings.Contains(call("list_people", `{"job_id":"three"}`), "Sam") || !strings.Contains(call("list_people", `{"job_id":"two"}`), "Sam") {
		t.Fatal("wrong job links")
	}
	call("update_job", `{"id":"three","lane":"find","status":"rejected","rejection_by":"user","user_remarks":"commute too long"}`)
	if raw := call("get_job", `{"id":"three"}`); !strings.Contains(raw, "commute too long") {
		t.Fatal(raw)
	}
}

func TestEditLinks(t *testing.T) {
	original := store.Person{JobID: "a", OtherJobIDs: []string{"b", "c"}}
	p := original
	if err := editLinks(&p, map[string]any{"unlink_job_id": "b"}); err != nil || p.OtherJobIDs[0] != "c" || original.OtherJobIDs[0] != "b" {
		t.Fatal(p, err)
	}
	if err := editLinks(&p, map[string]any{"link_job_id": "b", "other_job_ids": []string{}}); err == nil {
		t.Fatal("accepted conflicting link operations")
	}
}
