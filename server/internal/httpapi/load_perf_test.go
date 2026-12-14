package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
)

func onboardClient(t *testing.T) (*http.Client, string, string) {
	t.Helper()
	return onboardServer(t, testServer(t))
}

func onboardServer(t *testing.T, ts *httptest.Server) (*http.Client, string, string) {
	t.Helper()
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"perfadmin","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	if res.StatusCode != 200 {
		t.Fatalf("candidate %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate/resume", "application/pdf", "%PDF-1.4 resume", csrf)
	if res.StatusCode != 200 {
		t.Fatalf("resume %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	return client, ts.URL, csrf
}

func TestJobsListDefaultsToTenCards(t *testing.T) {
	client, base, csrf := onboardClient(t)
	for i := 0; i < 12; i++ {
		body := fmt.Sprintf(`{"company":"Co %d","title":"Eng %d","status":"discovered","apply_url":"https://example.com/jobs/%d","apply_packet":{"url":"https://example.com/jobs/%d"}}`, i, i, i, i)
		res := postJSON(t, client, base+"/api/jobs", body, csrf)
		if res.StatusCode != 201 {
			t.Fatalf("create %d %s", res.StatusCode, readBody(res))
		}
		res.Body.Close()
	}
	res, err := client.Get(base + "/api/jobs")
	if err != nil {
		t.Fatal(err)
	}
	raw := readBody(res)
	if res.StatusCode != 200 {
		t.Fatalf("list %d %s", res.StatusCode, raw)
	}
	if res.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("cache %s", res.Header.Get("Cache-Control"))
	}
	if strings.Contains(raw, "apply_packet") {
		t.Fatalf("card list leaked packet %s", raw)
	}
	var payload struct {
		Jobs    []map[string]any `json:"jobs"`
		Limit   int              `json:"limit"`
		Matched int              `json:"matched"`
		Total   int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Limit != 10 || len(payload.Jobs) != 10 {
		t.Fatalf("page %#v", payload)
	}
	if payload.Matched != 12 || payload.Total != 12 {
		t.Fatalf("counts %#v", payload)
	}
	res, err = client.Get(base + "/api/jobs?limit=100")
	if err != nil {
		t.Fatal(err)
	}
	raw = readBody(res)
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Limit != 10 || len(payload.Jobs) != 10 {
		t.Fatalf("clamped %#v", payload)
	}
	res, err = client.Get(base + "/api/jobs?apply_url=https://example.com/jobs/3")
	if err != nil {
		t.Fatal(err)
	}
	raw = readBody(res)
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Matched != 1 || len(payload.Jobs) != 1 {
		t.Fatalf("apply_url %#v %s", payload, raw)
	}
}

func TestMetricsETagAndShape(t *testing.T) {
	client, base, csrf := onboardClient(t)
	res := postJSON(t, client, base+"/api/jobs", `{"company":"Acme","title":"Eng","status":"discovered"}`, csrf)
	if res.StatusCode != 201 {
		t.Fatalf("create %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res, err := client.Get(base + "/api/metrics")
	if err != nil {
		t.Fatal(err)
	}
	raw := readBody(res)
	if res.StatusCode != 200 {
		t.Fatalf("metrics %d %s", res.StatusCode, raw)
	}
	etag := res.Header.Get("ETag")
	if etag == "" || !strings.Contains(res.Header.Get("Cache-Control"), "must-revalidate") {
		t.Fatalf("headers etag=%s cc=%s", etag, res.Header.Get("Cache-Control"))
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"jobs", "queue", "agents", "registry", "memory", "revision", "generated_at"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("missing %s %s", key, raw)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/api/metrics", nil)
	req.Header.Set("If-None-Match", etag)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotModified {
		t.Fatalf("304 got %d", res.StatusCode)
	}
}

func TestRegistryAndMemorySummaries(t *testing.T) {
	client, base, csrf := onboardClient(t)
	res, err := client.Get(base + "/api/registry/skills")
	if err != nil {
		t.Fatal(err)
	}
	raw := readBody(res)
	if strings.Contains(raw, `"body"`) {
		t.Fatalf("skills list leaked body %s", raw)
	}
	var skills struct {
		Skills []map[string]any `json:"skills"`
		Limit  int              `json:"limit"`
	}
	if err := json.Unmarshal([]byte(raw), &skills); err != nil {
		t.Fatal(err)
	}
	if skills.Limit != 10 {
		t.Fatalf("skill limit %d", skills.Limit)
	}
	res, err = client.Get(base + "/api/registry/mcps")
	if err != nil {
		t.Fatal(err)
	}
	raw = readBody(res)
	if strings.Contains(raw, `"capability"`) || strings.Contains(raw, `"install"`) {
		t.Fatalf("mcp list leaked detail %s", raw)
	}
	note := `{"pod":"common","kind":"hub_note","title":"Greenhouse quirk","body":"Greenhouse drops the session after one submit click on the apply form."}`
	res = postJSON(t, client, base+"/api/memory/items", note, csrf)
	if res.StatusCode != 201 && res.StatusCode != 200 {
		t.Fatalf("memory %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res, err = client.Get(base + "/api/memory/items")
	if err != nil {
		t.Fatal(err)
	}
	raw = readBody(res)
	if strings.Contains(raw, "Greenhouse drops the session") {
		t.Fatalf("memory list leaked body %s", raw)
	}
}

func TestJobsCacheDropsOnWrite(t *testing.T) {
	client, base, csrf := onboardClient(t)
	res := postJSON(t, client, base+"/api/jobs", `{"company":"Acme","title":"One","status":"discovered"}`, csrf)
	if res.StatusCode != 201 {
		t.Fatalf("create %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res, _ = client.Get(base + "/api/jobs")
	first := readBody(res)
	res = postJSON(t, client, base+"/api/jobs", `{"company":"Beta","title":"Two","status":"discovered"}`, csrf)
	if res.StatusCode != 201 {
		t.Fatalf("create2 %d %s", res.StatusCode, readBody(res))
	}
	res.Body.Close()
	res, _ = client.Get(base + "/api/jobs")
	second := readBody(res)
	if !strings.Contains(second, "Beta") {
		t.Fatalf("stale cache %s then %s", first, second)
	}
}
