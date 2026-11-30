package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/unownone/jobos/server/internal/agentflow"
)

func TestListLoopRecipes(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"loopadmin","password":"long-enough"}`, "")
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

	res, err := client.Get(ts.URL + "/api/loops/recipes")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(res)
	if res.StatusCode != 200 {
		t.Fatalf("recipes %d %s", res.StatusCode, body)
	}
	var payload struct {
		Recipes []agentflow.Recipe `json:"recipes"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Recipes) != 3 {
		t.Fatalf("count %d %s", len(payload.Recipes), body)
	}
	got := payload.Recipes[0].ID + payload.Recipes[1].ID + payload.Recipes[2].ID
	if !strings.Contains(got, "find") || !strings.Contains(got, "apply") || !strings.Contains(got, "outreach") {
		t.Fatalf("lanes %s", body)
	}
	if len(payload.Recipes[0].Nodes) != 0 {
		t.Fatalf("list should be skeletons %s", body)
	}
	res, err = client.Get(ts.URL + "/api/loops/recipes/find")
	if err != nil {
		t.Fatal(err)
	}
	detail := readBody(res)
	if res.StatusCode != 200 {
		t.Fatalf("lane %d %s", res.StatusCode, detail)
	}
	var one struct {
		Recipe agentflow.Recipe `json:"recipe"`
	}
	if err := json.Unmarshal([]byte(detail), &one); err != nil {
		t.Fatal(err)
	}
	if one.Recipe.Goal == "" || len(one.Recipe.Nodes) < 3 {
		t.Fatalf("find recipe %s", detail)
	}
}
