package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var clock = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
var filter = brief{"v1", "Bengaluru", "IN", 14, true, "engineer"}

func sample(n int) evidence {
	e := evidence{Employer: "Synthetic", Title: "Engineer", Req: fmt.Sprint(n), Source: "A", Checked: clock, Published: "2026-12-10", Quality: "original", Mode: "remote", Countries: []string{"worldwide"}, Apply: fmt.Sprintf("https://jobs.invalid/%d", n), Check: "usable", Fit: "verified", Requirements: "Engineer", Experience: "verified", Availability: "verified", Pay: "unpublished", Listed: "yes"}
	if n%3 != 0 {
		e.Mode = "hybrid"
		e.City = "Bengaluru"
		if n%3 == 2 {
			e.Listed = "no"
		}
	}
	return e
}
func TestEvidence(t *testing.T) {
	for _, tc := range []struct {
		patch func(*evidence)
		want  string
	}{
		{func(e *evidence) {}, "apply_ready"},
		{func(e *evidence) { e.Published = "2026-11-10"; e.Repost = "2026-12-13" }, "skipped"},
		{func(e *evidence) { e.Countries = nil }, "shortlisted"},
		{func(e *evidence) { e.Countries = []string{"US"} }, "skipped"},
		{func(e *evidence) { e.Check = "closed" }, "closed_expired"},
		{func(e *evidence) { e.Check = "403" }, "shortlisted"},
		{func(e *evidence) { e.Check = "unrendered" }, "shortlisted"},
		{func(e *evidence) { e.Apply = "" }, "shortlisted"},
		{func(e *evidence) { e.Availability = "weekends_unknown" }, "shortlisted"},
	} {
		e := sample(0)
		tc.patch(&e)
		if got, _ := review(filter, e, clock); got != tc.want {
			t.Errorf("%+v got %s", e, got)
		}
	}
}
func TestReplay(t *testing.T) { replay(t, store.NewMemory()) }
func TestIsolatedPostgresReplay(t *testing.T) {
	if os.Getenv("JOBOS_TEST_SOCKET") == "" {
		t.Skip("requires disposable PostgreSQL socket")
	}
	if s := os.Getenv("JOBOS_TEST_SOCKET"); !strings.HasPrefix(s, "/tmp/") || strings.ContainsAny(s, " \t\n") {
		t.Fatal("local socket required")
	}
	ctx := context.Background()
	db, err := store.OpenPostgres(ctx, "host="+os.Getenv("JOBOS_TEST_SOCKET")+" port=25439 user=jobos dbname=postgres sslmode=disable client_encoding=UTF8")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	replay(t, db)
	checkEvents(t, db)
	a := newID("fixture_")
	j := store.Job{AccountID: a, Company: "Synthetic", ReqID: "123", Title: "Engineer", ID: "1", Status: "apply_ready", UpdatedAt: "v1"}
	if err = db.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := db.FindDuplicate(ctx, a, "https://jobs.invalid/alt", "Synthetic", "Engineer", "", "123"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, ok, err := db.FindDuplicate(ctx, a, "", "Synthetic", "Engineer", "", "456"); err != nil || ok {
		t.Fatal(ok, err)
	}
	q := store.QueueItem{ID: newID("test_"), AccountID: a, Kind: "apply.ready", Status: "open", JobID: j.ID, DedupeKey: "approved:apply.ready:1:v1"}
	if err = db.SaveQueue(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := db.ClaimQueue(ctx, a, "worker", []string{q.Kind}, "1", "3"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := db.TakePermit(ctx, a, "worker", q.ID, q.Kind, "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.TakePermit(ctx, a, "worker", q.ID, q.Kind, "2"); err == nil {
		t.Fatal("permit issued twice")
	}
}
func replay(t *testing.T, db store.Store) {
	ctx := context.Background()
	a := newID("fixture_")
	at := clock
	call := func(op string, c command) gin.H {
		t.Helper()
		r, err := workflow(ctx, db, a, "worker", op, c, func() time.Time { return at })
		if err != nil {
			t.Fatal(op, err)
		}
		return r
	}
	start := call("start_run", command{Key: "start", Target: 100, Brief: filter, Sources: []string{"A"}})
	id := start["run_id"].(string)
	claim := command{RunID: id, Source: "A", Worker: "Piper", Key: "claim"}
	call("claim_partition", claim)
	claim.Key = "other"
	if _, err := workflow(ctx, db, a, "other", "claim_partition", claim, func() time.Time { return at }); err == nil {
		t.Fatal("double claim")
	}
	batch := command{RunID: id, Key: "batch", Source: "A", Epoch: 1, Cursor: "page 1"}
	for i := 0; i < 243; i++ {
		e := sample(i)
		if i >= 25 && i < 35 || i >= 169 && i < 190 {
			e.Availability = "unknown"
		}
		if i >= 35 && i < 168 || i >= 190 {
			e.Fit = "no"
		}
		batch.Records = append(batch.Records, e)
	}
	rest := batch.Records[168:]
	batch.Records = batch.Records[:168]
	call("checkpoint_run", batch)
	if call("checkpoint_run", batch)["replayed"] != true {
		t.Fatal("lost receipt")
	}
	batch.Stage = "discovered"
	batch.Key = "stage"
	batch.Records = rest
	s := call("checkpoint_run", batch)
	counts := s["counts"].(map[string]int)
	if counts["pending"] != 75 || counts["reviewed"] != 168 {
		t.Fatal(counts)
	}
	at = at.Add(3 * time.Minute)
	if len(call("get_run", command{RunID: id})["active"].(map[string]string)) != 0 {
		t.Fatal("stale worker")
	}
	call("claim_partition", claim)
	batch.Key = "stale"
	batch.Stage = ""
	if _, err := workflow(ctx, db, a, "worker", "checkpoint_run", batch, func() time.Time { return at }); err == nil {
		t.Fatal("stale lease accepted")
	}
	blocked := call("checkpoint_run", command{Key: "disconnect", RunID: id, Epoch: 2, Source: "A", Failure: "oauth_409"})
	if blocked["state"] != "blocked" {
		t.Fatal(blocked)
	}
	call("resume_run", command{RunID: id, Key: "resume"})
	claim.Key = "reclaim"
	call("claim_partition", claim)
	batch.Epoch = 3
	batch.Done = true
	batch.Key = "finish"
	call("checkpoint_run", batch)
	s = call("get_run", command{RunID: id})
	counts = s["counts"].(map[string]int)
	if counts["apply_ready"] != 26 || counts["conditional"] != 31 || counts["skipped"] != 186 || counts["reviewed"] != 243 || counts["pending"] != 0 || s["target_met"] != false || s["review_complete"] != true {
		t.Fatal(counts)
	}
	if q, err := db.ListQueue(ctx, a, "", ""); err != nil || len(q) != 0 {
		t.Fatal(q, err)
	}
	jobs, matched, _, err := db.ListJobs(ctx, store.JobFilter{AccountID: a, Limit: 300})
	if err != nil || matched != 243 || len(jobs) != 243 {
		t.Fatal(matched, len(jobs), err)
	}
	for _, j := range jobs {
		if j.Status == "discovered" || j.Status == "enriching" {
			t.Fatal(j.ID)
		}
	}
	for _, name := range []string{"Remote", "Fortune", "Normal"} {
		call("create_board", command{Name: name, Key: name})
	}
	c := command{Rule: true, RunID: id}
	c.Preview = call("preview_board_assignment", c)["preview"].(string)
	c.Key = "assign"
	if call("assign_jobs_to_boards", c)["changed"] != 243 || call("assign_jobs_to_boards", c)["changed"] != 0 {
		t.Fatal("assignment retry")
	}
	seen := map[string]bool{}
	for _, b := range call("list_boards", command{})["boards"].(map[string]*board) {
		if len(b.Members) != 81 {
			t.Fatal(b.Name, len(b.Members))
		}
		for id := range b.Members {
			if seen[id] {
				t.Fatal("overlap")
			}
			seen[id] = true
		}
	}
	if _, err = workflow(ctx, db, "other", "worker", "get_run", command{RunID: id}, func() time.Time { return at }); err == nil {
		t.Fatal("cross-workspace read")
	}
}
func TestWorkflowConnector(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"fixture","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf).Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	rpc := func(name, args string) string {
		return readBody(mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`))
	}
	catalog := readBody(mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`))
	if python, err := exec.LookPath("python3"); err == nil {
		snapshot := filepath.Join(t.TempDir(), "tools.json")
		if err = os.WriteFile(snapshot, []byte(catalog), 0600); err != nil {
			t.Fatal(err)
		}
		script := "../../../scripts/check_connector.py"
		if out, err := exec.Command(python, script, snapshot).CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
		out, err := exec.Command(python, script, "../../../e2e/fixtures/legacy-board-schema.json").CombinedOutput()
		if err == nil || !strings.Contains(string(out), "list_jobs.board_id") || !strings.Contains(string(out), "create_board") {
			t.Fatal(string(out))
		}
	}
	for name := range workflowFields {
		if !strings.Contains(catalog, `"name":"`+name+`"`) {
			t.Fatal(name)
		}
	}
	if !strings.Contains(catalog, "board_id") {
		t.Fatal("old connector")
	}
	for _, kind := range []string{"apply.ready", "outreach.ready", "apply.blocked_retry"} {
		body := `{"kind":"` + kind + `","job_id":"fake"}`
		if res = postJSON(t, client, ts.URL+"/api/queue/push", body, csrf); res.StatusCode != 403 {
			t.Fatal(readBody(res))
		}
		res.Body.Close()
		if out := rpc("queue_push", body); !strings.Contains(out, `"isError":true`) {
			t.Fatal(out)
		}
	}
	for _, action := range []string{"send", "submit"} {
		body := `{"id":"fake","action":"` + action + `"}`
		if res = postJSON(t, client, ts.URL+"/api/queue/permit", body, csrf); res.StatusCode != 403 {
			t.Fatal(readBody(res))
		}
		res.Body.Close()
		if out := rpc("take_action_permit", body); !strings.Contains(out, `"isError":true`) {
			t.Fatal(out)
		}
	}
	if out := rpc("create_board", `{"name":"Remote","operation_key":"remote"}`); !strings.Contains(out, "Remote") {
		t.Fatal(out)
	}
	if out := rpc("list_boards", "{}"); !strings.Contains(out, "Remote") {
		t.Fatal(out)
	}
	tool := func(name string, args gin.H) map[string]any {
		t.Helper()
		raw := rpc(name, string(mustJSON(args)))
		var out struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Result.IsError || len(out.Result.Content) == 0 {
			t.Fatal(name, raw)
		}
		var body map[string]any
		if err := json.Unmarshal([]byte(out.Result.Content[0].Text), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	for _, name := range []string{"Normal", "Fortune"} {
		tool("create_board", gin.H{"name": name, "operation_key": name})
	}
	start := tool("start_run", gin.H{"brief": filter, "sources": []string{"A"}, "operation_key": "start", "target": 100})
	id := start["run_id"]
	tool("claim_partition", gin.H{"run_id": id, "source": "A", "worker": "Piper", "operation_key": "claim"})
	rows := []evidence{}
	for i := 0; i < 243; i++ {
		e := sample(i)
		e.Checked = time.Now().UTC()
		e.Published = e.Checked.Format("2006-01-02")
		if i >= 26 {
			e.Experience = "unknown"
		}
		if i >= 57 {
			e.Fit = "no"
		}
		rows = append(rows, e)
	}
	tool("checkpoint_run", gin.H{"run_id": id, "source": "A", "epoch": 1, "done": true, "records": rows, "operation_key": "batch"})
	read := tool("get_run", gin.H{"run_id": id})
	if read["review_complete"] != true || read["counts"].(map[string]any)["apply_ready"] != float64(26) {
		t.Fatal(read)
	}
	args := gin.H{"run_id": id, "classify": true}
	args["preview"] = tool("preview_board_assignment", args)["preview"]
	args["operation_key"] = "assign"
	tool("assign_jobs_to_boards", args)
	boards := tool("list_boards", gin.H{})["boards"].(map[string]any)
	if len(boards) != 3 {
		t.Fatal(boards)
	}
	for bid := range boards {
		list := tool("list_jobs", gin.H{"board_id": bid})
		if list["matched"] != float64(81) {
			t.Fatal(bid, list["matched"])
		}
		response, err := client.Get(ts.URL + "/api/jobs?board_id=" + bid)
		if err != nil {
			t.Fatal(err)
		}
		var result struct{ Matched int }
		if err = json.Unmarshal([]byte(readBody(response)), &result); err != nil || result.Matched != 81 {
			t.Fatal(err, result)
		}
	}

	res = postJSON(t, client, ts.URL+"/api/jobs", `{"id":"approval-example","company":"Synthetic approval","title":"Test","status":"apply_ready","apply_packet":{"url":"https://jobs.invalid/demo","steps":["submit"]}}`, csrf)
	if res.StatusCode != 201 {
		t.Fatal(readBody(res))
	}
	res.Body.Close()
	link := tool("get_action_approval_link", gin.H{"id": "approval-example", "action": "submit"})
	u, err := url.Parse(strAny(link["review_url"]))
	if err != nil || u.Path != "/board" || u.Query().Get("revision") == "" || link["authorized"] != false {
		t.Fatal(link, err)
	}
	q, err := client.Get(ts.URL + "/api/queue")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readBody(q), "apply.ready") {
		t.Fatal("approval link queued work")
	}
	res = patchJSON(t, client, ts.URL+"/api/jobs/approval-example", `{"notes":"changed"}`, csrf)
	if res.StatusCode != 200 {
		t.Fatal(readBody(res))
	}
	res.Body.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/jobs/approval-example/authorize", strings.NewReader(`{"action":"submit"}`))
	req.Header.Set("X-CSRF", csrf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", u.Query().Get("revision"))
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 409 {
		t.Fatal(res.StatusCode, readBody(res))
	}
	res.Body.Close()
}

func TestConcurrentRequisitionAndRevision(t *testing.T) {
	db := store.NewMemory()
	ctx := context.Background()
	call := func(op string, c command) (gin.H, error) {
		return workflow(ctx, db, "a", "owner", op, c, func() time.Time { return clock })
	}
	b := filter
	b.City = "Chennai"
	r, err := call("start_run", command{Key: "start", Target: 1, Brief: b, Sources: []string{"A", "B"}})
	if err != nil {
		t.Fatal(err)
	}
	id := r["run_id"].(string)
	done := make(chan error, 2)
	for _, s := range []string{"A", "B"} {
		go func(src string) {
			_, err := call("claim_partition", command{RunID: id, Key: "claim" + src, Worker: src, Source: src})
			if err == nil {
				e := sample(1)
				e.Source = src
				e.Apply += "/" + src
				_, err = call("checkpoint_run", command{RunID: id, Key: src, Epoch: 1, Source: src, Records: []evidence{e}})
			}
			done <- err
		}(s)
	}
	for i := 0; i < 2; i++ {
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
	r, _ = call("get_run", command{RunID: id})
	counts := r["counts"].(map[string]int)
	if counts["duplicates"] != 1 || counts["skipped"] != 1 {
		t.Fatal(counts)
	}
	r, err = call("revise_run", command{Key: "change", RunID: id, Brief: filter})
	if err != nil {
		t.Fatal(err)
	}
	job := r["pending_ids"].([]string)[0]
	j, _ := db.Job(ctx, "a", job)
	j.Notes = "keep this"
	db.SaveJob(ctx, j)
	call("claim_partition", command{RunID: id, Source: "A", Key: "new", Worker: "new"})
	_, err = call("checkpoint_run", command{RunID: id, Key: "review", Epoch: 2, Source: "A", Records: []evidence{sample(1)}})
	if err != nil {
		t.Fatal(err)
	}
	j, _ = db.Job(ctx, "a", job)
	if j.Status != "apply_ready" || j.Notes != "keep this" {
		t.Fatal(j)
	}
	r, _ = call("get_run", command{RunID: id, JobID: job})
	if len(r["history"].([]decision)) != 2 {
		t.Fatal(r)
	}
}
func TestExecutionFailsClosed(t *testing.T) {
	ctx := context.Background()
	db := store.NewMemory()
	j := store.Job{ID: "j", AccountID: "a", Status: "apply_ready", UpdatedAt: "v1"}
	db.SaveJob(ctx, j)
	q := store.QueueItem{ID: "q", AccountID: "a", Kind: "apply.ready", Status: "open", JobID: j.ID, DedupeKey: "apply.ready:j"}
	db.SaveQueue(ctx, q)
	calls := 0
	provider := func() { calls++; t.Fatal("external provider reached") }
	// A misclassified Apply lane has neither an approval nor an executable claim.
	for _, kind := range []string{"apply.ready", "outreach.ready"} {
		if _, ok, _ := db.ClaimQueue(ctx, "a", "worker", []string{kind}, "1", "3"); ok {
			provider()
		}
		if _, err := db.TakePermit(ctx, "a", "worker", "q", kind, "2"); err == nil {
			provider()
		}
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	q.DedupeKey = "approved:apply.ready:j:v1"
	db.SaveQueue(ctx, q)
	if _, ok, _ := db.ClaimQueue(ctx, "a", "worker", []string{q.Kind}, "1", "3"); !ok {
		t.Fatal("missing claim")
	}
	if _, err := db.TakePermit(ctx, "a", "other", "q", q.Kind, "2"); err == nil {
		provider()
	}
	if _, err := db.TakePermit(ctx, "a", "worker", "q", q.Kind, "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.TakePermit(ctx, "a", "worker", "q", q.Kind, "2"); err == nil {
		provider()
	}
}

func TestWorkedExamplesUseCatalog(t *testing.T) {
	catalog := map[string]gin.H{}
	for _, tool := range toolCatalog() {
		catalog[tool["name"].(string)] = tool["inputSchema"].(gin.H)
	}
	var check func(gin.H, any)
	check = func(schema gin.H, value any) {
		if msg := checkSchema(schema, value); msg != "" {
			t.Fatal(msg)
		}
		if arr, ok := value.([]any); ok {
			for _, v := range arr {
				check(schema["items"].(gin.H), v)
			}
		}
		if obj, ok := value.(map[string]any); ok {
			props := schema["properties"].(gin.H)
			for key, v := range obj {
				field, ok := props[key].(gin.H)
				if !ok {
					t.Fatal("unknown field", key)
				}
				check(field, v)
			}
			if required, ok := schema["required"].([]string); ok {
				for _, k := range required {
					if obj[k] == nil {
						t.Fatal("missing", k)
					}
				}
			}
		}
	}
	for _, slug := range []string{"job-discovery", "board-management"} {
		body, err := os.ReadFile("../../../skills/" + slug + "/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		blocks := regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllSubmatch(body, -1)
		if len(blocks) == 0 {
			t.Fatal(slug)
		}
		for _, block := range blocks {
			var steps []struct {
				Tool string
				Args map[string]any
			}
			if err = json.Unmarshal(block[1], &steps); err != nil {
				t.Fatal(slug, err)
			}
			for _, step := range steps {
				if catalog[step.Tool] == nil {
					t.Fatal(step.Tool)
				}
				check(catalog[step.Tool], step.Args)
			}
		}
	}
}
func TestBoardConflictAndUnknown(t *testing.T) {
	e := sample(1)
	e.Listed = "unknown"
	if boardClass(e) != "" {
		t.Fatal("unverified listing")
	}
	e.Mode = "unknown"
	e.Listed = "yes"
	if boardClass(e) != "" {
		t.Fatal("unverified mode")
	}
	db := store.NewMemory()
	ctx := context.Background()
	j := store.Job{ID: "1", AccountID: "a", Notes: "keep", Status: "skipped"}
	db.SaveJob(ctx, j)
	call := func(op string, in command) (gin.H, error) {
		return workflow(ctx, db, "a", "worker", op, in, func() time.Time { return clock })
	}
	b, _ := call("create_board", command{Name: "Remote", Key: "one"})
	c := command{Board: b["board"].(*board).ID, IDs: []string{"1"}}
	prev, _ := call("preview_board_assignment", c)
	call("create_board", command{Name: "Other", Key: "two"})
	c.Preview = prev["preview"].(string)
	c.Key = "assign"
	if _, err := call("assign_jobs_to_boards", c); err == nil {
		t.Fatal("stale preview")
	}
	prev, _ = call("preview_board_assignment", c)
	c.Preview = prev["preview"].(string)
	if _, err := call("assign_jobs_to_boards", c); err != nil {
		t.Fatal(err)
	}
	got, _ := db.Job(ctx, "a", "1")
	if got.Notes != j.Notes || got.Status != j.Status {
		t.Fatal(got)
	}
}

func TestBoundedBackoff(t *testing.T) {
	db := store.NewMemory()
	at := clock
	call := func(op string, c command) (gin.H, error) {
		return workflow(context.Background(), db, "fixture", "worker", op, c, func() time.Time { return at })
	}
	r, err := call("start_run", command{Key: "start", Target: 1, Brief: filter, Sources: []string{"A"}})
	if err != nil {
		t.Fatal(err)
	}
	id := r["run_id"].(string)
	for attempt := 1; attempt <= 4; attempt++ {
		claim := command{RunID: id, Source: "A", Worker: "worker", Key: fmt.Sprintf("claim-%d", attempt)}
		if _, err = call("claim_partition", claim); err != nil {
			t.Fatal(err)
		}
		r, err = call("checkpoint_run", command{RunID: id, Epoch: attempt, Source: "A", Key: fmt.Sprintf("failure-%d", attempt), Failure: "transient"})
		if err != nil {
			t.Fatal(err)
		}
		claim.Key += "early"
		if _, err = call("claim_partition", claim); err == nil {
			t.Fatal("retry too early")
		}
		at = at.Add(time.Second << uint(attempt-1))
	}
	if r["state"] != "blocked" {
		t.Fatal("retry budget exceeded")
	}
}

func TestPartitionCompletion(t *testing.T) {
	for _, stage := range []string{"discovered", "enriching"} {
		t.Run(stage, func(t *testing.T) {
			db := store.NewMemory()
			call := func(op string, c command) gin.H {
				t.Helper()
				result, err := workflow(context.Background(), db, "test", "worker", op, c, func() time.Time { return clock })
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			id := call("start_run", command{Key: "start", Target: 1, Brief: filter, Sources: []string{"A", "B"}})["run_id"].(string)
			for _, src := range []string{"A", "B"} {
				call("claim_partition", command{Key: src, RunID: id, Source: src, Worker: src})
			}
			a := command{Key: "stage", RunID: id, Source: "A", Epoch: 1, Records: []evidence{sample(1)}, Stage: stage, Done: true}
			call("checkpoint_run", a)
			call("checkpoint_run", command{Key: "finish B", RunID: id, Source: "B", Epoch: 1, Done: true})
			state := call("get_run", command{RunID: id})
			parts := state["partitions"].(map[string]*partition)
			if parts["A"].Done || !parts["B"].Done || state["remaining"] != 1 {
				t.Fatalf("A done=%v, B done=%v", parts["A"].Done, parts["B"].Done)
			}
			a.Stage = ""
			a.Key = "review"
			if call("checkpoint_run", a)["review_complete"] != true {
				t.Fatal("review still pending")
			}
		})
	}
}

func TestCheckpointEvents(t *testing.T) { checkEvents(t, store.NewMemory()) }
func checkEvents(t *testing.T, db store.Store) {
	ctx := context.Background()
	a := newID("events_")
	call := func(op string, c command) gin.H {
		t.Helper()
		result, err := workflow(ctx, db, a, "reviewer", op, c, func() time.Time { return clock })
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	id := call("start_run", command{Key: "start", Target: 1, Brief: filter, Sources: []string{"A"}})["run_id"].(string)
	call("claim_partition", command{Key: "claim", RunID: id, Source: "A", Worker: "A"})
	batch := command{Key: "stage", RunID: id, Source: "A", Epoch: 1, Records: []evidence{sample(1)}, Stage: "discovered"}
	job := call("checkpoint_run", batch)["pending_ids"].([]string)[0]
	call("checkpoint_run", batch)
	batch.Stage = ""
	batch.Key = "review"
	batch.Done = true
	call("checkpoint_run", batch)
	call("checkpoint_run", batch)
	events, err := db.ListEvents(ctx, a, job, 10)
	if err != nil || len(events) != 2 {
		t.Fatalf("wanted two job events, got %v, err %v", events, err)
	}
	patch, create := events[0], events[1]
	if create.Action != "create" || create.FromStatus != "" || create.ToStatus != "discovered" || patch.Action != "patch" || patch.FromStatus != "discovered" || patch.ToStatus != "apply_ready" || patch.Actor != "reviewer" {
		t.Fatal(events)
	}
}

// Advance the fake clock at lock acquisition, without relying on a sleep.
type delayedStore struct {
	store.Store
	advance func()
}

func (d delayedStore) Workflow(ctx context.Context, a string, write, load bool, fn store.WorkflowChange) error {
	return d.Store.Workflow(ctx, a, write, load, func(raw []byte, jobs map[string]store.Job, delta *store.BoardDelta) ([]byte, []store.WorkflowMutation, error) {
		d.advance()
		return fn(raw, jobs, delta)
	})
}
func TestLockedCheckpoint(t *testing.T) {
	db := store.NewMemory()
	at := clock
	call := func(s store.Store, op string, c command) (gin.H, error) {
		return workflow(context.Background(), s, "a", "worker", op, c, func() time.Time { return at })
	}
	r, err := call(db, "start_run", command{Key: "start", Brief: filter, Target: 1, Sources: []string{"A"}})
	if err != nil {
		t.Fatal(err)
	}
	id := r["run_id"].(string)
	if _, err = call(db, "claim_partition", command{Key: "claim", RunID: id, Source: "A", Worker: "Test"}); err != nil {
		t.Fatal(err)
	}
	a, b := sample(0), sample(3)
	b.Req = ""
	for key, ev := range map[string]evidence{"first": a, "second": b} {
		if err = db.SaveJob(context.Background(), store.Job{AccountID: "a", ID: key, Company: ev.Employer, ReqID: ev.Req, ApplyURL: ev.Apply, Status: "discovered"}); err != nil {
			t.Fatal(err)
		}
	}
	a.Apply = b.Apply
	c := command{Key: "review", Source: "A", Epoch: 1, RunID: id, Records: []evidence{a}}
	if _, err = call(db, "checkpoint_run", c); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
	at = clock.Add(119 * time.Second)
	late := delayedStore{db, func() { at = clock.Add(121 * time.Second) }}
	if _, err = call(late, "heartbeat_partition", command{Key: "heartbeat", Source: "A", Epoch: 1, RunID: id}); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatal(err)
	}
}
