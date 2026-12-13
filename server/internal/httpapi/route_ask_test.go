package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRouteAskHTTPLoop(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"routada","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)

	listed := mcpCall(t, ts.URL, access, session, `{"jsonrpc":"2.0","id":20,"method":"tools/list","params":{}}`)
	listBody := readBody(listed)
	var catalog struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Annotations struct {
					ReadOnly bool `json:"readOnlyHint"`
				} `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(listBody), &catalog); err != nil {
		t.Fatal(err)
	}
	var sawRoute, sawAsk bool
	for _, tool := range catalog.Result.Tools {
		if tool.Name == "route_ask" {
			sawRoute = true
			if !tool.Annotations.ReadOnly {
				t.Fatalf("route_ask annotations %#v", tool.Annotations)
			}
			if !strings.Contains(tool.Description, "Vague find/apply/outreach") {
				t.Fatal(tool.Description)
			}
		}
		if tool.Name == "ask_session_lanes" {
			sawAsk = true
			if !strings.Contains(tool.Description, "route_ask says ask_user") {
				t.Fatal(tool.Description)
			}
		}
	}
	if !sawRoute || !sawAsk {
		t.Fatalf("tools route=%v ask=%v", sawRoute, sawAsk)
	}

	route := mcpToolText(t, ts.URL, access, session, 21, "route_ask", `{"text":"hey find me jobs"}`)
	var decision struct {
		Lane  string   `json:"lane"`
		Enter bool     `json:"enter_loop"`
		Ask   bool     `json:"ask_user"`
		Now   []string `json:"skills_now"`
	}
	if err := json.Unmarshal([]byte(route), &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Lane != "find" || !decision.Enter || decision.Ask {
		t.Fatalf("route_ask %s", route)
	}
	if len(decision.Now) != 1 || decision.Now[0] != "job-discovery" {
		t.Fatalf("skills_now %s", route)
	}

	hello := mcpToolText(t, ts.URL, access, session, 22, "route_ask", `{"text":"hello"}`)
	var asked struct {
		Ask      bool   `json:"ask_user"`
		Enter    bool   `json:"enter_loop"`
		Question string `json:"question"`
	}
	if err := json.Unmarshal([]byte(hello), &asked); err != nil || !asked.Ask || asked.Enter || asked.Question == "" {
		t.Fatalf("hello %s", hello)
	}

	listedJobs := mcpToolText(t, ts.URL, access, session, 23, "route_ask", `{"text":"list jobs"}`)
	var specific struct {
		Enter    bool `json:"enter_loop"`
		Specific bool `json:"specific"`
		Ask      bool `json:"ask_user"`
	}
	if err := json.Unmarshal([]byte(listedJobs), &specific); err != nil || specific.Enter || specific.Ask || !specific.Specific {
		t.Fatalf("list jobs %s", listedJobs)
	}

	startedText := mcpToolText(t, ts.URL, access, session, 24, "get_started", `{"text":"hey find me jobs"}`)
	if !strings.Contains(startedText, `"enter_loop": true`) || !strings.Contains(startedText, "route_ask first") {
		t.Fatalf("get_started %s", startedText)
	}

	_ = mcpToolText(t, ts.URL, access, session, 25, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 26, "report_capabilities", `{"browser":true,"email":false}`)
	start := mcpToolText(t, ts.URL, access, session, 27, "start_loop", `{"lane":"find"}`)
	var started struct {
		LoopID   string `json:"loop_id"`
		Adoption struct {
			SkillsNow []string `json:"skills_now"`
			MCPs      []struct {
				Slug string `json:"slug"`
			} `json:"mcps"`
			Instruction string `json:"instruction"`
		} `json:"adoption"`
	}
	if err := json.Unmarshal([]byte(start), &started); err != nil || started.LoopID == "" {
		t.Fatalf("start_loop %s", start)
	}
	if len(started.Adoption.SkillsNow) != 1 || started.Adoption.SkillsNow[0] != "job-discovery" {
		t.Fatalf("adoption skills %s", start)
	}
	if len(started.Adoption.MCPs) != 1 || started.Adoption.MCPs[0].Slug != "indeed" {
		t.Fatalf("adoption mcp %s", start)
	}
	if strings.Contains(started.Adoption.Instruction, "\n") {
		t.Fatalf("adoption instruction should be one line: %q", started.Adoption.Instruction)
	}

	ended := mcpToolText(t, ts.URL, access, session, 28, "end_loop", `{"loop_id":"`+started.LoopID+`"}`)
	var finish struct {
		Status string `json:"status"`
		Nudge  struct {
			Lane        string `json:"lane"`
			Prompt      string `json:"prompt"`
			Instruction string `json:"instruction"`
		} `json:"nudge"`
	}
	if err := json.Unmarshal([]byte(ended), &finish); err != nil {
		t.Fatalf("end_loop %s", ended)
	}
	if finish.Status != "ended" || finish.Nudge.Lane != "apply" {
		t.Fatalf("nudge %#v %s", finish, ended)
	}
	if !strings.Contains(strings.ToLower(finish.Nudge.Prompt+" "+finish.Nudge.Instruction), "apply") {
		t.Fatalf("nudge text %#v", finish.Nudge)
	}
	if !strings.Contains(finish.Nudge.Instruction, "until the human says so") {
		t.Fatal(finish.Nudge.Instruction)
	}
}

func TestStartLoopStopsWhenCandidateMissing(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"unboarded","password":"long-enough"}`, "")
	if res.StatusCode != 200 {
		t.Fatalf("signup %d %s", res.StatusCode, readBody(res))
	}
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 2, "set_session_lanes", `{"lanes":["find"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 3, "report_capabilities", `{"browser":true,"email":false}`)

	text, isErr := mcpToolResult(t, ts.URL, access, session, 4, "start_loop", `{"lane":"find"}`)
	if !isErr {
		t.Fatalf("start_loop ran without a candidate: %s", text)
	}
	var stopped map[string]any
	if err := json.Unmarshal([]byte(text), &stopped); err != nil {
		t.Fatalf("start_loop error shape %v %s", err, text)
	}
	if stopped["missing_field"] != "full_name" {
		t.Fatalf("next missing field %#v", stopped)
	}
	if !strings.Contains(strAny(stopped["error"]), "real name") {
		t.Fatalf("onboarding stop %#v", stopped)
	}
	if _, ok := stopped["loop_id"]; ok {
		t.Fatalf("start_loop claimed a loop: %s", text)
	}
	if _, ok := stopped["loop"]; ok {
		t.Fatalf("start_loop claimed a loop: %s", text)
	}
	if status, _ := stopped["status"].(string); status == "running" {
		t.Fatalf("start_loop claimed a running loop: %s", text)
	}
	if strings.Contains(text, `"status": "running"`) || strings.Contains(text, `"status":"running"`) {
		t.Fatalf("start_loop claimed a running loop: %s", text)
	}

	statusReq, err := http.NewRequest(http.MethodGet, ts.URL+"/api/agent/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	statusReq.Header.Set("X-CSRF", csrf)
	statusRes, err := client.Do(statusReq)
	if err != nil {
		t.Fatal(err)
	}
	statusBody := readBody(statusRes)
	if statusRes.StatusCode != 200 {
		t.Fatalf("status %d %s", statusRes.StatusCode, statusBody)
	}
	var live struct {
		Onboarded bool `json:"candidate_onboarded"`
		Grants    []struct {
			Session struct {
				Loop *struct {
					Status string `json:"status"`
				} `json:"loop"`
			} `json:"session"`
		} `json:"grants"`
	}
	if err := json.Unmarshal([]byte(statusBody), &live); err != nil {
		t.Fatal(err)
	}
	if live.Onboarded {
		t.Fatalf("fixture onboarded a candidate: %s", statusBody)
	}
	for _, grant := range live.Grants {
		if grant.Session.Loop != nil {
			t.Fatalf("status claims a loop is running: %s", statusBody)
		}
	}
}

func TestBlockedApplySkillifyKeepsBlockedNudge(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"skillifyblock","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate/resume", "application/pdf", "%PDF-1.4 resume", csrf)
	res.Body.Close()
	created := postJSON(t, client, ts.URL+"/api/jobs", `{"company":"Obscura","title":"Engineer","status":"apply_ready","ats":"obscura-board","apply_url":"https://example.com/obscura"}`, csrf)
	if created.StatusCode != 201 {
		t.Fatalf("create job %d %s", created.StatusCode, readBody(created))
	}
	created.Body.Close()

	access, session := mcpOAuthSession(t, client, ts.URL, csrf)
	_ = mcpToolText(t, ts.URL, access, session, 40, "set_session_lanes", `{"lanes":["apply"]}`)
	_ = mcpToolText(t, ts.URL, access, session, 41, "report_capabilities", `{"browser":true,"email":false}`)
	start := mcpToolText(t, ts.URL, access, session, 42, "start_loop", `{"lane":"apply"}`)
	var started struct {
		LoopID string `json:"loop_id"`
	}
	if err := json.Unmarshal([]byte(start), &started); err != nil || started.LoopID == "" {
		t.Fatalf("start_loop %s", start)
	}
	_ = mcpToolText(t, ts.URL, access, session, 43, "next_loop", `{"loop_id":"`+started.LoopID+`","status":"blocked","note":"work auth answer missing","memory_report":{"nothing_new":true,"reason":"blocked on work auth"}}`)

	askedText := mcpToolText(t, ts.URL, access, session, 44, "end_loop", `{"loop_id":"`+started.LoopID+`"}`)
	var asked struct {
		Status string `json:"status"`
		Loop   struct {
			Status     string `json:"status"`
			EndOutcome string `json:"end_outcome"`
		} `json:"loop"`
		AskUser struct {
			Questions []struct {
				ID string `json:"id"`
			} `json:"questions"`
		} `json:"ask_user"`
	}
	if err := json.Unmarshal([]byte(askedText), &asked); err != nil {
		t.Fatalf("end_loop ask %s", askedText)
	}
	if asked.Status != "awaiting_skillify" || asked.Loop.EndOutcome != "blocked" {
		t.Fatalf("skillify ask status=%q outcome=%q %s", asked.Status, asked.Loop.EndOutcome, askedText)
	}
	if len(asked.AskUser.Questions) == 0 || asked.AskUser.Questions[0].ID != "portal:obscura-board" {
		t.Fatalf("questions %#v", asked.AskUser.Questions)
	}

	ended := mcpToolText(t, ts.URL, access, session, 45, "end_loop", `{"loop_id":"`+started.LoopID+`","answers":[{"id":"portal:obscura-board","yes":false}]}`)
	var finish struct {
		Status string `json:"status"`
		Nudge  struct {
			Lane        string `json:"lane"`
			Prompt      string `json:"prompt"`
			Instruction string `json:"instruction"`
		} `json:"nudge"`
		Loop struct {
			EndOutcome string `json:"end_outcome"`
		} `json:"loop"`
	}
	if err := json.Unmarshal([]byte(ended), &finish); err != nil {
		t.Fatalf("end_loop answers %s", ended)
	}
	if finish.Status != "ended" || finish.Loop.EndOutcome != "blocked" {
		t.Fatalf("ended %#v %s", finish, ended)
	}
	if finish.Nudge.Lane != "find" {
		t.Fatalf("blocked apply nudged %q, want find: %#v", finish.Nudge.Lane, finish.Nudge)
	}
	blob := finish.Nudge.Prompt + " " + finish.Nudge.Instruction
	if !strings.Contains(finish.Nudge.Instruction, "nudge find") || !strings.Contains(blob, "ask for that") {
		t.Fatalf("blocked guidance missing in %#v", finish.Nudge)
	}
	if strings.Contains(blob, "Next is outreach") || strings.Contains(blob, "Next lane is outreach") {
		t.Fatalf("finished-apply nudge %#v", finish.Nudge)
	}
}

func TestRouteAskReadOnlyAnnotation(t *testing.T) {
	found := false
	for _, tool := range annotateTools(toolCatalog()) {
		if tool["name"] != "route_ask" {
			continue
		}
		found = true
		ann, _ := tool["annotations"].(gin.H)
		if ann["readOnlyHint"] != true {
			t.Fatalf("%#v", tool["annotations"])
		}
	}
	if !found {
		t.Fatal("missing route_ask")
	}
}
