package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/store"
)

func TestResumeAICompactMCP(t *testing.T) {
	t.Setenv("RESUME_AI_ENABLED", "false")
	ts, _ := parityTestServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"resumeowner","password":"long-enough"}`, "")
	csrf := res.Header.Get("X-CSRF")
	res.Body.Close()
	putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf).Body.Close()
	putBody(t, client, ts.URL+"/api/candidate/resume", "application/pdf", "%PDF-original", csrf).Body.Close()
	token, session := mcpOAuthSession(t, client, ts.URL, csrf)
	for _, name := range []string{"resume_connect", "resume_source", "resume_variant"} {
		found := false
		for _, tool := range advertisedTools("board") {
			if tool["name"] == name {
				found = true
			}
		}
		if !found {
			t.Fatal("missing compact tool", name)
		}
	}
	for _, name := range []string{"resume_connect", "resume_source"} {
		raw := mcpToolText(t, ts.URL, token, session, 110, name, `{"action":"status"}`)
		if !strings.Contains(raw, `"enabled": false`) {
			t.Fatal(raw)
		}
	}
	raw := mcpToolText(t, ts.URL, token, session, 111, "resume_source", `{"action":"consent"}`)
	if !strings.Contains(raw, "confirmation_required") {
		t.Fatal(raw)
	}
	raw = mcpToolText(t, ts.URL, token, session, 112, "get_resume", `{"metadata_only":true}`)
	if !strings.Contains(raw, `"present": true`) || strings.Contains(raw, "base64") {
		t.Fatal(raw)
	}
}

func TestResumeAIPipeline(t *testing.T) {
	// A narrow mock of the provider's Streamable HTTP wire contract.
	drafts := []gin.H{}
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     int
			Method string
			Params struct {
				Name      string
				Arguments gin.H
			}
		}
		if json.NewDecoder(r.Body).Decode(&msg) != nil || r.Header.Get("Authorization") != "Bearer synthetic" {
			w.WriteHeader(401)
			return
		}
		var result gin.H
		switch msg.Method {
		case "initialize":
			result = gin.H{"protocolVersion": "2025-03-26"}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = gin.H{"tools": []gin.H{{"name": "workspace"}, {"name": "draft_save"}, {"name": "draft_fork"}, {"name": "import_stage"}, {"name": "block_propose"}, {"name": "draft_compare"}}}
		case "tools/call":
			switch msg.Params.Name {
			case "draft_save", "draft_fork":
				id := "base"
				if msg.Params.Name == "draft_fork" {
					id = "fork"
				}
				drafts = append(drafts, gin.H{"id": id, "name": msg.Params.Arguments["name"], "revision": 1, "children": []gin.H{{"id": "line", "text": "Synthetic"}}})
			}
			data := gin.H{"drafts": drafts, "folders": []gin.H{{"id": "inbox"}}, "templates": []gin.H{{"design": gin.H{"font": "Inter"}}}}
			if msg.Params.Name == "import_stage" {
				data = gin.H{"children": []gin.H{{"id": "line", "text": "Synthetic"}}, "warnings": []string{}}
			}
			encoded, _ := json.Marshal(data)
			if msg.Params.Name == "draft_compare" {
				encoded = []byte(`[{"blockId":"line","field":"text","original":"Synthetic","incoming":"Edited","conflict":false}]`)
			}
			result = gin.H{"content": []gin.H{{"type": "text", "text": string(encoded)}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(gin.H{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer remote.Close()
	old := resumeProviderHTTP
	resumeProviderHTTP = remote.Client()
	defer func() { resumeProviderHTTP = old }()
	secret := strings.Repeat("x", 32)
	t.Setenv("RESUME_AI_ENABLED", "true")
	t.Setenv("RESUME_AI_ORIGIN", remote.URL)
	t.Setenv("RESUME_AI_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte(secret)))
	t.Setenv("JOBOS_RESUME_TRANSFER_SECRET", secret)
	s := &Server{Blobs: blob.NewMemory(), DB: store.NewMemory()}
	s.Cfg.PublicURL = "https://app.example"
	p := principal{AccountID: "tenant", UserID: "admin", Role: "admin", Auth: "session", SessionID: "session"}
	ctx := context.Background()
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		t.Fatal(err)
	}
	err = s.saveResumeLink(ctx, p, cfg, resumeLinkRecord{ID: "link", Issuer: remote.URL, Owner: resumeRemoteIdentity{Subject: "firebase-uid", Label: "Synthetic"}, Scopes: []string{"read", "write"}, Tokens: resumeTokens{Access: "synthetic"}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	call := func(action string, a gin.H, wantErr bool) gin.H {
		t.Helper()
		a["action"] = action
		name := "resume_source"
		if a["job_id"] != nil {
			name = "resume_variant"
		}
		out, err := s.resumeAction(c, p, name, a)
		if (err != nil) != wantErr {
			t.Fatalf("%s: %v %#v", action, err, out)
		}
		return out
	}
	pdf := []byte("%PDF-original")
	digest := resumeHash(pdf)
	s.Blobs.Put(ctx, p.AccountID, resumeKey, pdf, "application/pdf", "current.pdf")
	call("consent", gin.H{"digest": "stale"}, true)
	call("consent", gin.H{"digest": digest}, false)
	s.Blobs.Put(ctx, p.AccountID, resumeKey, []byte("%PDF-other"), "application/pdf", "other.pdf")
	call("import", gin.H{"digest": digest, "draft": map[string]any{}}, true)
	s.Blobs.Put(ctx, p.AccountID, resumeKey, pdf, "application/pdf", "current.pdf")
	staged := call("stage", gin.H{"digest": digest, "rows": []any{}}, false)
	raw, _ := json.Marshal(staged["draft"])
	var draft map[string]any
	json.Unmarshal(raw, &draft)
	call("import", gin.H{"digest": digest, "draft": draft}, false)
	call("import", gin.H{"digest": digest, "draft": draft}, true)
	call("select", gin.H{"id": "base", "revision": 1}, false)
	call("mode", gin.H{"id": "other", "revision": 1, "mode": "auto"}, true)
	call("mode", gin.H{"id": "base", "revision": 2, "mode": "auto"}, true)
	call("mode", gin.H{"id": "base", "revision": 1, "mode": "manual"}, false)
	job := store.Job{AccountID: p.AccountID, ID: "role", Company: "Example", Title: "Designer"}
	if err = s.DB.SaveJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	call("prepare", gin.H{"job_id": "role"}, false)
	call("prepare", gin.H{"job_id": "role"}, false)
	if len(drafts) != 2 {
		t.Fatal("duplicate fork")
	}
	call("propose", gin.H{"job_id": "role", "reference": "resume-ai:v1:draft:base:1:line"}, true)
	changes, ok := call("compare", gin.H{"job_id": "role"}, false)["changes"].([]gin.H)
	if !ok || len(changes) != 1 || changes[0]["incoming"] != "Edited" {
		t.Fatal("comparison lost the incoming edit")
	}
	transfer := call("review", gin.H{"job_id": "role"}, false)
	claims := validResumeReceiptClaims(time.Now())
	data := []byte("%PDF-tailored")
	claims["iss"] = remote.URL
	claims["draftId"] = "fork"
	claims["revisionId"] = 1
	claims["jti"] = transfer["transfer"]
	claims["nonce"] = transfer["nonce"]
	claims["digest"] = resumeHash(data)
	upload := gin.H{"job_id": "role", "receipt": makeResumeReceipt(t, []byte(secret), claims, "HS256"), "base64": base64.StdEncoding.EncodeToString(data)}
	call("upload", upload, false)
	call("upload", upload, true)
	if _, _, err = s.resumeAttachment(c, p, "role"); err == nil {
		t.Fatal("unapproved attachment")
	}
	call("approve", gin.H{"job_id": "role", "digest": digest}, true)
	call("approve", gin.H{"job_id": "role", "digest": resumeHash(data)}, false)
	key, _, err := s.resumeAttachment(c, p, "role")
	if err != nil || key == resumeKey {
		t.Fatal(key, err)
	}
	obj, _ := s.Blobs.Get(ctx, p.AccountID, resumeKey)
	if string(obj.Content) != string(pdf) {
		t.Fatal("changed original")
	}
	job.Description = "new requirements"
	s.DB.SaveJob(ctx, job)
	if _, _, err = s.resumeAttachment(c, p, "role"); err == nil {
		t.Fatal("stale attachment")
	}
	p.Role = "discovery"
	call("list", gin.H{}, true)
}
