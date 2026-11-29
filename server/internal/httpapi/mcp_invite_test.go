package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

func TestInviteMCPPromptIsURLOnly(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"mcpops","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	res = putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()

	created := postJSON(t, client, ts.URL+"/api/invites", `{}`, csrf)
	body := readBody(created)
	if created.StatusCode != 200 {
		t.Fatalf("invite %d %s", created.StatusCode, body)
	}
	var payload struct {
		Prompt     string             `json:"prompt"`
		APIKey     string             `json:"api_key"`
		MCPURL     string             `json:"mcp_url"`
		MCPClients []MCPClientSnippet `json:"mcp_clients"`
		Invite     struct {
			Mode  string `json:"mode"`
			Track string `json:"track"`
		} `json:"invite"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.APIKey != "" {
		t.Fatalf("invite must not mint an API key: %s", body)
	}
	if payload.Invite.Mode != "agent" || payload.Invite.Track != "" {
		t.Fatalf("invite %#v", payload.Invite)
	}
	if !strings.Contains(payload.Prompt, "/mcp") || !strings.Contains(payload.Prompt, "Name yourself") {
		t.Fatalf("prompt %q", payload.Prompt)
	}
	if payload.MCPURL == "" || !strings.HasSuffix(payload.MCPURL, "/mcp") {
		t.Fatalf("mcp_url %q", payload.MCPURL)
	}
	if len(payload.MCPClients) < 4 {
		t.Fatalf("mcp_clients %#v", payload.MCPClients)
	}
	if strings.Contains(payload.MCPClients[0].Config, "Authorization") {
		t.Fatalf("snippet should be URL-only")
	}

	denied := mcpCall(t, ts.URL, "jh_agt_pastedkey", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"Cursor"}}}`)
	deniedBody := readBody(denied)
	if denied.StatusCode != 401 {
		t.Fatalf("api key init %d %s", denied.StatusCode, deniedBody)
	}
	if !strings.Contains(denied.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("WWW-Authenticate %s", denied.Header.Get("WWW-Authenticate"))
	}
}
