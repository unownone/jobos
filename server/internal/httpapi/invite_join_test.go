package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

func TestInviteCreateIsAgentPrompt(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ops","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()

	created := postJSON(t, client, ts.URL+"/api/invites", `{"track":"outreach","mode":"owner_only"}`, csrf)
	body := readBody(created)
	if created.StatusCode != 200 {
		t.Fatalf("invite %d %s", created.StatusCode, body)
	}
	if strings.Contains(body, `"api_key"`) && strings.Contains(body, "jh_") {
		t.Fatalf("create invite should not return a Hub API key: %s", body)
	}
	var payload struct {
		Prompt string `json:"prompt"`
		Secret string `json:"secret"`
		Invite struct {
			ID    string `json:"id"`
			Mode  string `json:"mode"`
			Track string `json:"track"`
		} `json:"invite"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Invite.Mode != "agent" {
		t.Fatalf("mode %s", payload.Invite.Mode)
	}
	if !strings.Contains(payload.Prompt, "pick your own track") {
		t.Fatalf("prompt %s", payload.Prompt)
	}

	join := postJSON(t, client, ts.URL+"/api/auth/join", `{"invite_id":"`+payload.Invite.ID+`","s":"`+payload.Secret+`","display_name":"rest-bot"}`, "")
	jbody := readBody(join)
	if join.StatusCode != 200 || !strings.Contains(jbody, `"kind":"agent"`) {
		t.Fatalf("join %d %s", join.StatusCode, jbody)
	}
	if !strings.Contains(jbody, "jh_agt_") {
		t.Fatalf("join REST key missing: %s", jbody)
	}
}

func TestLegacyOwnerThenAgentsSecondJoinIsAgent(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"ops2","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()

	created := postJSON(t, client, ts.URL+"/api/invites", `{}`, csrf)
	body := readBody(created)
	var inv struct {
		Secret string `json:"secret"`
		Invite struct {
			ID string `json:"id"`
		} `json:"invite"`
	}
	if err := json.Unmarshal([]byte(body), &inv); err != nil {
		t.Fatal(err)
	}
	first := postJSON(t, client, ts.URL+"/api/auth/join", `{"invite_id":"`+inv.Invite.ID+`","s":"`+inv.Secret+`","display_name":"disco-owner"}`, "")
	if first.StatusCode != 200 || !strings.Contains(readBody(first), `"kind":"agent"`) {
		t.Fatalf("first join should be agent")
	}
	second := postJSON(t, client, ts.URL+"/api/auth/join", `{"invite_id":"`+inv.Invite.ID+`","s":"`+inv.Secret+`","display_name":"disco-agent"}`, "")
	agentBody := readBody(second)
	if second.StatusCode != 200 || !strings.Contains(agentBody, `"kind":"agent"`) {
		t.Fatalf("second join %d %s", second.StatusCode, agentBody)
	}
}
