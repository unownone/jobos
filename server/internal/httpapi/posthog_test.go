package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
)

func TestAnalyticsEnvironmentFromPublicURL(t *testing.T) {
	if got := analyticsEnvironmentFromPublicURL("https://jobs.ikr.one"); got != "production" {
		t.Fatalf("production: %s", got)
	}
	if got := analyticsEnvironmentFromPublicURL("http://127.0.0.1:8787"); got != "development" {
		t.Fatalf("development: %s", got)
	}
	if got := analyticsEnvironmentFromPublicURL("https://jobos-command-xyz.run.app"); got != "preview" {
		t.Fatalf("preview: %s", got)
	}
}

func TestCaptureMCPToolSendsProductTagsWithoutArguments(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	ingest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/i/v0/e/" {
			t.Errorf("path %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		mu.Lock()
		bodies = append(bodies, payload)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ingest.Close()

	db := store.NewMemory()
	srv := New(config.Config{
		PostHogKey:        "phc_test",
		PostHogHost:       ingest.URL,
		PublicURL:         "https://jobs.ikr.one",
		FirebaseProjectID: "jobos-509314",
	}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())

	srv.captureMCPTool(agentflow.Grant{AccountID: "acct-1", UserID: "user-1"}, "list_jobs", "ok")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(bodies)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(bodies) != 1 {
		mu.Unlock()
		t.Fatalf("captured %d", len(bodies))
	}
	got := bodies[0]
	mu.Unlock()
	if got["event"] != "mcp_tool_call" || got["distinct_id"] != "account:acct-1" {
		t.Fatalf("event %#v", got)
	}
	props, _ := got["properties"].(map[string]any)
	if props["product"] != "jobos" || props["environment"] != "production" || props["tool"] != "list_jobs" || props["source"] != "mcp" {
		t.Fatalf("properties %#v", props)
	}
	if _, ok := props["arguments"]; ok {
		t.Fatal("tool arguments must stay off analytics")
	}
	if props["$process_person_profile"] != false {
		t.Fatalf("unsigned account should not create a person profile: %#v", props)
	}

	srv.captureMCPTool(agentflow.Grant{AccountID: "acct-1"}, "heartbeat", "ok")
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	n := len(bodies)
	mu.Unlock()
	if n != 1 {
		t.Fatalf("heartbeat should stay untracked, got %d", n)
	}
}

func TestCaptureMCPToolNoopsWithoutKey(t *testing.T) {
	called := false
	ingest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer ingest.Close()
	srv := New(config.Config{PostHogHost: ingest.URL, PublicURL: "https://jobs.ikr.one"}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	srv.captureMCPTool(agentflow.Grant{AccountID: "acct-1"}, "list_jobs", "ok")
	time.Sleep(50 * time.Millisecond)
	if called {
		t.Fatal("capture ran without POSTHOG_KEY")
	}
}
