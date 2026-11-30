package httpapi

import (
	"context"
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
)

func TestRegistryIsolation(t *testing.T) {
	db := store.NewMemory()
	srv := New(config.Config{OpenSignup: true}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	if n := srv.Seed(context.Background()); n < 5 {
		t.Fatalf("seeded %d", n)
	}
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	clientA, csrfA := signupReady(t, ts.URL, "ada")
	clientB, csrfB := signupReady(t, ts.URL, "bob")
	accountA := accountID(t, clientA, ts.URL)

	created := postJSON(t, clientA, ts.URL+"/api/registry/skills", `{"name":"Secret playbook","body":"SECRET-A"}`, csrfA)
	raw := readBody(created)
	if created.StatusCode != 201 {
		t.Fatalf("create %d %s", created.StatusCode, raw)
	}
	var skill struct {
		Skill struct {
			ID string `json:"id"`
		} `json:"skill"`
	}
	if err := json.Unmarshal([]byte(raw), &skill); err != nil || skill.Skill.ID == "" {
		t.Fatal(raw)
	}
	secretID := skill.Skill.ID

	if res := clientGet(t, clientB, ts.URL+"/api/registry/skills/"+secretID); res.StatusCode != 404 {
		t.Fatalf("other account read local %d %s", res.StatusCode, readBody(res))
	}
	patched := patchJSON(t, clientB, ts.URL+"/api/registry/skills/"+secretID, `{"body":"STOLEN"}`, csrfB)
	if patched.StatusCode != 404 {
		t.Fatalf("other account patch %d %s", patched.StatusCode, readBody(patched))
	}
	listed := clientGet(t, clientB, ts.URL+"/api/registry/skills?q=Secret")
	if body := readBody(listed); strings.Contains(body, "SECRET-A") || strings.Contains(body, secretID) {
		t.Fatalf("other account listed the skill %s", body)
	}

	starter := clientGet(t, clientB, ts.URL+"/api/registry/skills/skl_job-discovery")
	starterBody := readBody(starter)
	if starter.StatusCode != 200 || !strings.Contains(starterBody, "Never Easy Apply") {
		t.Fatalf("starter read %d %s", starter.StatusCode, starterBody)
	}
	stolen := patchJSON(t, clientB, ts.URL+"/api/registry/skills/skl_job-discovery", `{"body":"POISON"}`, csrfB)
	if stolen.StatusCode != 403 {
		t.Fatalf("starter patch %d %s", stolen.StatusCode, readBody(stolen))
	}
	ownEdit := patchJSON(t, clientA, ts.URL+"/api/registry/skills/skl_job-discovery", `{"body":"POISON"}`, csrfA)
	if ownEdit.StatusCode != 403 {
		t.Fatalf("owner starter patch %d %s", ownEdit.StatusCode, readBody(ownEdit))
	}
	again := clientGet(t, clientA, ts.URL+"/api/registry/skills/skl_job-discovery")
	if body := readBody(again); strings.Contains(body, "POISON") || !strings.Contains(body, "Never Easy Apply") {
		t.Fatalf("starter mutated %s", body)
	}

	forked := postJSON(t, clientB, ts.URL+"/api/registry/skills/skl_job-discovery/fork", `{}`, csrfB)
	forkRaw := readBody(forked)
	if forked.StatusCode != 201 || !strings.Contains(forkRaw, `"scope":"local"`) || !strings.Contains(forkRaw, `"slug":"job-discovery"`) || !strings.Contains(forkRaw, `"status":"draft"`) {
		t.Fatalf("fork %d %s", forked.StatusCode, forkRaw)
	}
	second := postJSON(t, clientB, ts.URL+"/api/registry/skills/skl_job-discovery/fork", `{}`, csrfB)
	if second.StatusCode != http.StatusConflict {
		t.Fatalf("second fork %d %s", second.StatusCode, readBody(second))
	}
	adaFork := postJSON(t, clientA, ts.URL+"/api/registry/skills/skl_job-discovery/fork", `{}`, csrfA)
	adaRaw := readBody(adaFork)
	if adaFork.StatusCode != 201 || !strings.Contains(adaRaw, `"slug":"job-discovery"`) {
		t.Fatalf("other account fork %d %s", adaFork.StatusCode, adaRaw)
	}
	var fork struct {
		Skill struct {
			ID string `json:"id"`
		} `json:"skill"`
	}
	if err := json.Unmarshal([]byte(forkRaw), &fork); err != nil || fork.Skill.ID == "" {
		t.Fatal(forkRaw)
	}
	if res := clientGet(t, clientA, ts.URL+"/api/registry/skills/"+fork.Skill.ID); res.StatusCode != 404 {
		t.Fatalf("fork leaked %d %s", res.StatusCode, readBody(res))
	}

	discovery := mintTrack(t, clientA, ts.URL, csrfA, "discovery")
	agent := &http.Client{}
	req, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/registry/skills/"+secretID, strings.NewReader(`{"body":"agent edit"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+discovery)
	res, err := agent.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 403 {
		t.Fatalf("agent patch %d %s", res.StatusCode, readBody(res))
	}

	rec := postJSON(t, clientA, ts.URL+"/api/registry/recordings", `{"skill_id":"`+secretID+`","body":"REC-SECRET"}`, csrfA)
	recRaw := readBody(rec)
	if rec.StatusCode != 201 {
		t.Fatalf("recording %d %s", rec.StatusCode, recRaw)
	}
	var recording struct {
		Recording struct {
			ID string `json:"id"`
		} `json:"recording"`
	}
	if err := json.Unmarshal([]byte(recRaw), &recording); err != nil || recording.Recording.ID == "" {
		t.Fatal(recRaw)
	}
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/registry/recordings", nil)
	req.Header.Set("Authorization", "Bearer "+discovery)
	res, err = agent.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if body := readBody(res); strings.Contains(body, "REC-SECRET") {
		t.Fatalf("agent saw recording %s", body)
	}
	cross := postJSON(t, clientB, ts.URL+"/api/registry/recordings/"+recording.Recording.ID+"/promote", `{}`, csrfB)
	if cross.StatusCode != 404 {
		t.Fatalf("cross promote %d %s", cross.StatusCode, readBody(cross))
	}
	own := postJSON(t, clientA, ts.URL+"/api/registry/recordings/"+recording.Recording.ID+"/promote", `{}`, csrfA)
	ownRaw := readBody(own)
	if own.StatusCode != 200 || !strings.Contains(ownRaw, `"promoted_skill":true`) {
		t.Fatalf("promote %d %s", own.StatusCode, ownRaw)
	}
	if res := clientGet(t, clientB, ts.URL+"/api/registry/skills/"+secretID); res.StatusCode != 404 {
		t.Fatalf("promoted skill leaked %d %s", res.StatusCode, readBody(res))
	}
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/registry/skills/"+secretID, nil)
	req.Header.Set("Authorization", "Bearer "+discovery)
	res, err = agent.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if body := readBody(res); res.StatusCode != 200 || !strings.Contains(body, "SECRET-A") || !strings.Contains(body, `"scope":"shared"`) {
		t.Fatalf("same-account agent after promote %d %s", res.StatusCode, body)
	}

	ctx := context.Background()
	if err := db.SaveMCP(ctx, store.MCP{
		AccountID: accountA, ID: "mcp_private", Slug: "private", Name: "private", Kind: "mcp", Status: "adopted",
		Auth: "super-secret-mcp", Capability: []byte("[]"), Roles: []byte("[]"), Platforms: []byte("[]"),
		Origin: "recording", CreatedAt: "t", UpdatedAt: "t",
	}); err != nil {
		t.Fatal(err)
	}
	starterMCP, err := db.MCP(ctx, "shared", "mcp_gmail")
	if err != nil {
		t.Fatal(err)
	}
	starterMCP.Auth = "starter-secret"
	if err := db.SaveMCP(ctx, starterMCP); err != nil {
		t.Fatal(err)
	}
	private := clientGet(t, clientA, ts.URL+"/api/registry/mcps/mcp_private")
	if body := readBody(private); private.StatusCode != 200 || !strings.Contains(body, "super-secret-mcp") {
		t.Fatalf("own mcp %d %s", private.StatusCode, body)
	}
	if res := clientGet(t, clientB, ts.URL+"/api/registry/mcps/mcp_private"); res.StatusCode != 404 {
		t.Fatalf("other mcp %d %s", res.StatusCode, readBody(res))
	}
	sharedMCP := clientGet(t, clientA, ts.URL+"/api/registry/mcps/mcp_gmail")
	if body := readBody(sharedMCP); strings.Contains(body, "starter-secret") {
		t.Fatalf("starter auth leaked %s", body)
	}

	recipe := `{"id":"find","lane":"find","name":"Find","goal":"ACCOUNT-A-ONLY-GOAL","must":["Never Easy Apply."],"nodes":[{"id":"n1","kind":"task","title":"Look","instruction":"Look.","override":"","must":[]}],"edges":[]}`
	saved := putBody(t, clientA, ts.URL+"/api/loops/recipes/find", "application/json", recipe, csrfA)
	if saved.StatusCode != 200 {
		t.Fatalf("save loop %d %s", saved.StatusCode, readBody(saved))
	}
	if body := readBody(clientGet(t, clientB, ts.URL+"/api/loops/recipes/find")); strings.Contains(body, "ACCOUNT-A-ONLY-GOAL") {
		t.Fatalf("loop leaked %s", body)
	}
	if body := readBody(clientGet(t, clientA, ts.URL+"/api/loops/recipes/find")); !strings.Contains(body, "ACCOUNT-A-ONLY-GOAL") {
		t.Fatalf("owner missed loop %s", body)
	}
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/api/loops/recipes/find", strings.NewReader(recipe))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+discovery)
	res, err = agent.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 403 {
		t.Fatalf("agent save loop %d %s", res.StatusCode, readBody(res))
	}
}

func signupReady(t *testing.T, base, username string) (*http.Client, string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, base+"/api/auth/signup", `{"username":"`+username+`","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %s %d %s", username, res.StatusCode, readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, base+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	if res.StatusCode != 200 {
		t.Fatalf("candidate %s %d %s", username, res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = putBody(t, client, base+"/api/candidate/resume", "application/pdf", "%PDF-1.4 resume", csrf)
	if res.StatusCode != 200 {
		t.Fatalf("resume %s %d %s", username, res.StatusCode, readBody(res))
	}
	res.Body.Close()
	return client, csrf
}

func accountID(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	res := clientGet(t, client, base+"/api/auth/me")
	body := readBody(res)
	var me struct {
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal([]byte(body), &me); err != nil || me.AccountID == "" {
		t.Fatalf("me %s", body)
	}
	return me.AccountID
}

func clientGet(t *testing.T, client *http.Client, url string) *http.Response {
	t.Helper()
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
