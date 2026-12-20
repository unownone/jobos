package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
)

// The Node subprocess hosts the actual OAuth, MCP and receipt handlers. Use a
// loopback TLS server so Hub discovery and certificate checks stay enabled.
func startResumeWorker(t *testing.T) *httptest.Server {
	t.Helper()
	root := os.Getenv("RESUME_AI_TEST_ROOT")
	if root == "" {
		t.Skip("set RESUME_AI_TEST_ROOT to a Resume-AI checkout with npm dependencies")
	}
	script, err := filepath.Abs("testdata/resume-worker.mjs")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "node", script)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "JOBOS_RESUME_TRANSFER_SECRET=" + os.Getenv("JOBOS_RESUME_TRANSFER_SECRET")}
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	in, out := json.NewEncoder(stdin), json.NewDecoder(stdout)
	var mu sync.Mutex
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		headers := map[string]string{}
		for k := range r.Header {
			headers[k] = r.Header.Get(k)
		}
		if err = in.Encode(gin.H{"url": "https://" + r.Host + r.URL.RequestURI(), "method": r.Method, "headers": headers, "body": string(body)}); err != nil {
			t.Error(err)
			return
		}
		var reply struct {
			Status     int
			Type, Body string
		}
		if err = out.Decode(&reply); err != nil {
			t.Error(err)
			return
		}
		if reply.Status >= 400 {
			t.Logf("Worker %s returned %d", r.URL.Path, reply.Status)
		}
		w.Header().Set("Content-Type", reply.Type)
		w.WriteHeader(reply.Status)
		io.WriteString(w, reply.Body)
	}))
	old := resumeProviderHTTP
	resumeProviderHTTP = ts.Client()
	t.Cleanup(func() { ts.Close(); resumeProviderHTTP = old })
	return ts
}

func TestResumeAIRealWorker(t *testing.T) {
	t.Setenv("JOBOS_RESUME_TRANSFER_SECRET", random(32))
	worker := startResumeWorker(t)
	t.Setenv("RESUME_AI_ENABLED", "true")
	t.Setenv("RESUME_AI_ORIGIN", worker.URL)
	t.Setenv("RESUME_AI_CLIENT_ID", "")
	t.Setenv("RESUME_AI_SECRET_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	s := New(config.Config{PublicURL: "https://hub.example"}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	p := principal{Role: "admin", AccountID: "synthetic", UserID: "owner", SessionID: "browser", Auth: "session"}
	ctx := context.Background()
	if err := s.DB.CreateAccount(ctx, store.Account{ID: p.AccountID, Username: "synthetic"}, store.User{ID: p.UserID, AccountID: p.AccountID, Kind: "admin"}); err != nil {
		t.Fatal(err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	ownerPost := func(target string, body gin.H) gin.H {
		t.Helper()
		if !strings.HasPrefix(target, worker.URL+"/") {
			t.Fatal("unexpected owner URL")
		}
		req, err := http.NewRequest("POST", target, strings.NewReader(string(mustJSON(body))))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", worker.URL)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer dev")
		resp, err := worker.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out gin.H
		if err = json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("owner %s: %d %v", req.URL.Path, resp.StatusCode, err)
		}
		return out
	}
	target, err := s.startResumeLink(ctx, p, "import", "/profile")
	if err != nil {
		t.Fatal(err)
	}
	redirect, err := url.Parse(strAny(ownerPost(target, gin.H{"decision": "allow"})["redirect_uri"]))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.resumeLinkCallbackResult(ctx, p, redirect.Host, redirect.Query()); err != nil {
		t.Fatal(err)
	}
	view, err := s.resumeLinkStatus(ctx, p)
	if err != nil || view.Linked || view.Challenge == "" {
		t.Fatal("missing separate account confirmation", err)
	}
	if err = s.confirmResumeLink(ctx, p, view.Challenge, "allow"); err != nil {
		t.Fatal(err)
	}
	source := func(action string, a gin.H) gin.H {
		t.Helper()
		a["action"] = action
		result, err := s.resumeAction(c, p, "resume_source", a)
		if err != nil {
			t.Fatal(action, err)
		}
		return result
	}
	pdf := []byte("%PDF-1.4 synthetic original")
	if err = s.Blobs.Put(ctx, p.AccountID, resumeKey, pdf, "application/pdf", "original.pdf"); err != nil {
		t.Fatal(err)
	}
	digest := resumeHash(pdf)
	rows := []gin.H{{"sourceId": "line1", "kind": "paragraph", "runs": []gin.H{{"text": "Built dashboards for analysts"}}}}
	stage := gin.H{"action": "stage", "digest": digest, "rows": rows}
	if _, err = s.resumeAction(c, p, "resume_source", stage); err == nil {
		t.Fatal("staged without consent")
	}
	source("consent", gin.H{"digest": digest})
	preview := source("stage", stage)
	// Round trip through JSON as the web client does.
	var draft map[string]any
	if err = json.Unmarshal(mustJSON(preview["draft"]), &draft); err != nil {
		t.Fatal(err)
	}
	imported := source("import", gin.H{"digest": digest, "draft": draft})["imported"].(gin.H)
	source("select", gin.H{"id": imported["id"], "revision": imported["revision"]})
	job := store.Job{AccountID: p.AccountID, ID: "analyst", Company: "Synthetic", Title: "Data Analyst"}
	if err = s.DB.SaveJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	variant := func(action string, a gin.H) gin.H {
		t.Helper()
		a["action"] = action
		a["job_id"] = job.ID
		result, err := s.resumeAction(c, p, "resume_variant", a)
		if err != nil {
			t.Fatal(action, err)
		}
		return result
	}
	fork := variant("prepare", gin.H{})
	if fork["id"] == imported["id"] {
		t.Fatal("base reused instead of private fork")
	}
	proposed := variant("propose", gin.H{"reference": "resume-ai:v1:draft:" + strAny(fork["id"]) + ":1:import-row-1", "instruction": "Clarify the wording", "edits": []gin.H{{"blockId": "import-row-1", "text": "Developed dashboards for analysts"}}})
	if proposed["reviewRequired"] != true {
		t.Fatal("proposal skipped review")
	}
	ownerPost(worker.URL+"/api/review_ai", gin.H{"requestId": proposed["requestId"], "accept": true})
	if variant("status", gin.H{})["revision"] != 2 {
		t.Fatal("accepted changes missing")
	}
	changes := variant("compare", gin.H{})["changes"]
	diff, ok := changes.([]gin.H)
	if !ok || len(diff) != 1 || diff[0]["incoming"] != "Developed dashboards for analysts" || diff[0]["local"] != "Built dashboards for analysts" || diff[0]["conflict"] != false {
		t.Fatal("comparison omitted accepted edit")
	}
	transfer := variant("review", gin.H{})
	data := []byte("%PDF-1.4 synthetic tailored")
	signed := ownerPost(worker.URL+"/api/jobos-transfer", gin.H{"jobosOrigin": s.Cfg.PublicURL, "transferId": transfer["transfer"], "nonce": transfer["nonce"], "draftId": fork["id"], "revisionId": transfer["revision"], "digest": resumeHash(data)})
	upload := gin.H{"receipt": signed["receipt"], "base64": base64.StdEncoding.EncodeToString(data)}
	if variant("upload", upload)["verified"] != true {
		t.Fatal("receipt not verified")
	}
	if _, err = s.resumeAction(c, p, "resume_variant", upload); err == nil {
		t.Fatal("receipt replay")
	}
	if _, _, err = s.resumeAttachment(c, p, job.ID); err == nil {
		t.Fatal("unapproved attachment")
	}
	variant("approve", gin.H{"digest": resumeHash(data)})
	key, hash, err := s.resumeAttachment(c, p, job.ID)
	if err != nil || hash != resumeHash(data) || key == resumeKey {
		t.Fatal("wrong artifact", err)
	}
	grant := agentflow.Grant{AccountID: p.AccountID, UserID: p.UserID}
	attachment, err := s.toolGetResume(c, grant, gin.H{"job_id": job.ID})
	if err != nil || attachment["base64"] != upload["base64"] || attachment["digest"] != hash {
		t.Fatal("MCP did not return approved bytes", err)
	}
	other := job
	other.ID = "different-job"
	if err = s.DB.SaveJob(ctx, other); err != nil {
		t.Fatal(err)
	}
	if _, err = s.toolGetResume(c, grant, gin.H{"job_id": other.ID}); err == nil {
		t.Fatal("approval leaked across jobs")
	}
	if err = s.resumeLinkDisconnect(ctx, p); err != nil {
		t.Fatal(err)
	}
	if source("status", gin.H{})["linked"] != false {
		t.Fatal("still linked")
	}
	original, err := s.Blobs.Get(ctx, p.AccountID, resumeKey)
	if err != nil || resumeHash(original.Content) != digest {
		t.Fatal("original changed")
	}
}
