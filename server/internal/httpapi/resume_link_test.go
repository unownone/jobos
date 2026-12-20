package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
)

func TestResumeOAuthLifecycle(t *testing.T) {
	ctx := context.Background()
	var registrations, exchanges, refreshes, revocations atomic.Int32
	var challenge atomic.Value
	var wrongSubject atomic.Bool
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := "https://" + r.Host
		resource := origin + "/mcp"
		w.Header().Set("Content-Type", "application/json")
		write := func(data any) { _ = json.NewEncoder(w).Encode(data) }
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			write(map[string]any{"resource": resource, "authorization_servers": []string{origin}})
		case "/.well-known/oauth-authorization-server":
			write(map[string]any{
				"issuer": origin, "authorization_endpoint": origin + "/oauth/authorize",
				"token_endpoint": origin + "/oauth/token", "registration_endpoint": origin + "/oauth/register", "revocation_endpoint": origin + "/oauth/revoke",
				"code_challenge_methods_supported": []string{"S256"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
				"scopes_supported": []string{"read", "write", "publish"}, "authorization_response_iss_parameter_supported": true,
			})
		case "/oauth/register":
			registrations.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			write(map[string]any{"client_id": "test-client", "redirect_uris": body["redirect_uris"]})
		case "/oauth/token":
			if r.ParseForm() != nil || r.PostForm.Get("resource") != resource || r.PostForm.Get("client_id") != "test-client" {
				t.Error("token exchange omitted resource or client ID")
			}
			switch r.PostForm.Get("grant_type") {
			case "authorization_code":
				exchanges.Add(1)
				sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
				if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge.Load() || r.PostForm.Get("redirect_uri") != "https://hub.example"+resumeCallback {
					t.Error("token exchange had wrong PKCE verifier or redirect")
				}
			case "refresh_token":
				refreshes.Add(1)
				if r.PostForm.Get("refresh_token") != "private-refresh" {
					t.Error("token exchange had wrong refresh token")
				}
			default:
				t.Error("unexpected grant type")
			}
			scope := "read"
			if r.PostForm.Get("code") == "write-code" {
				scope = "read write"
			}
			write(map[string]any{"access_token": "private-access", "refresh_token": "private-refresh", "token_type": "Bearer", "expires_in": 3600, "scope": scope})
		case "/oauth/revoke":
			revocations.Add(1)
			write(map[string]any{})
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer private-access" {
				t.Error("MCP authorization omitted or invalid")
			}
			var rpc struct {
				ID     int
				Method string
				Params struct{ Name string }
			}
			_ = json.NewDecoder(r.Body).Decode(&rpc)
			var result any
			switch rpc.Method {
			case "initialize":
				result = map[string]string{"protocolVersion": "2025-03-26"}
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
				return
			case "tools/list":
				result = map[string]any{"tools": []map[string]string{{"name": "account_identity"}, {"name": "workspace"}}}
			case "tools/call":
				switch rpc.Params.Name {
				case "account_identity":
					subject := "resume-stable-id"
					if wrongSubject.Load() {
						subject = "other-stable-id"
					}
					result = map[string]any{"content": []map[string]string{{"type": "text", "text": `{"subject":"` + subject + `","label":"Resume AI test account"}`}}}
				case "workspace":
					result = map[string]any{"structuredContent": map[string]bool{"ok": true}}
				default:
					t.Error("unexpected remote tool")
				}
			default:
				t.Error("unexpected remote method")
			}
			write(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": result})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	savedHTTP := resumeProviderHTTP
	resumeProviderHTTP = provider.Client()
	t.Cleanup(func() { resumeProviderHTTP = savedHTTP })
	t.Setenv("RESUME_AI_ENABLED", "true")
	t.Setenv("RESUME_AI_ORIGIN", provider.URL)
	t.Setenv("RESUME_AI_SECRET_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("RESUME_AI_CLIENT_ID", "")
	s := New(config.Config{PublicURL: "https://hub.example"}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	p := principal{Role: "admin", UserID: "user", AccountID: "tenant", SessionID: "browser-session", Auth: "session", Actor: "jobOS test account"}
	otherBrowser := p
	otherBrowser.SessionID = "other-session"
	otherTenant := p
	otherTenant.AccountID = "other-tenant"
	agent := p
	agent.Auth = "mcp"
	start := func(action string) url.Values {
		t.Helper()
		target, err := s.startResumeLink(ctx, p, action, "/onboarding")
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		challenge.Store(q.Get("code_challenge"))
		return q
	}
	callback := func(p principal, query url.Values) (string, error) {
		return s.resumeLinkCallbackResult(ctx, p, "hub.example", query)
	}
	query := url.Values{"iss": {provider.URL}, "code": {"test-code"}}
	if _, err := s.startResumeLink(ctx, agent, "select", ""); !errors.Is(err, errResumeForbidden) {
		t.Fatalf("MCP agent started a browser consent transaction: %v", err)
	}
	q := start("select")
	query.Set("state", q.Get("state"))
	if q.Get("scope") != "read" || q.Get("resource") != provider.URL+"/mcp" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("incorrect authorization request: %v", q)
	}
	for _, wrong := range []principal{otherBrowser, otherTenant} {
		if _, err := callback(wrong, query); !errors.Is(err, errResumeTransaction) {
			t.Fatalf("different tenant/session accepted: %v", err)
		}
	}
	query.Set("iss", "https://different-issuer.example")
	if _, err := callback(p, query); !errors.Is(err, errResumeTransaction) {
		t.Fatalf("different issuer accepted: %v", err)
	}
	query.Set("iss", provider.URL)
	if target, err := callback(p, query); err != nil || target != "/onboarding?resume_ai=confirm" {
		t.Fatalf("callback = %q, %v", target, err)
	}
	if _, err := callback(p, query); !errors.Is(err, errResumeTransaction) || exchanges.Load() != 1 {
		t.Fatalf("callback replay accepted: %v", err)
	}
	view, err := s.resumeLinkStatus(ctx, p)
	if err != nil || view.Linked || view.Status != "pending_confirmation" || view.Challenge == "" ||
		view.RemoteLabel != "Resume AI test account" || view.OwnerLabel != p.Actor {
		t.Fatalf("unexpected pending view: %+v, %v", view, err)
	}
	if _, err := s.Blobs.Get(ctx, p.AccountID, resumeLinkBlob(p)); !errors.Is(err, blob.ErrNotFound) {
		t.Fatal("persisted an unconfirmed grant")
	}
	for _, wrong := range []principal{agent, otherBrowser, otherTenant} {
		if err := s.confirmResumeLink(ctx, wrong, view.Challenge, "allow"); err == nil {
			t.Fatal("accepted confirmation from a different tenant/session")
		}
	}
	if err := s.confirmResumeLink(ctx, p, view.Challenge, "allow"); err != nil {
		t.Fatal(err)
	}
	if err := s.confirmResumeLink(ctx, p, view.Challenge, "allow"); !errors.Is(err, errResumeTransaction) {
		t.Fatalf("confirmation replay accepted: %v", err)
	}
	object, err := s.Blobs.Get(ctx, p.AccountID, resumeLinkBlob(p))
	if err != nil || bytes.Contains(object.Content, []byte("private-access")) || bytes.Contains(object.Content, []byte("private-refresh")) {
		t.Fatalf("link credentials were not encrypted: %v", err)
	}
	if err := s.Blobs.Put(ctx, otherTenant.AccountID, resumeLinkBlob(otherTenant), object.Content, object.ContentType, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.resumeLinkStatus(ctx, otherTenant); !errors.Is(err, errResumeStore) {
		t.Fatalf("cross-tenant ciphertext moved successfully: %v", err)
	}
	var workspace map[string]bool
	if err := s.resumeTool(ctx, p, "workspace", nil, &workspace); err != nil || !workspace["ok"] {
		t.Fatalf("workspace lookup = %v, %v", workspace, err)
	}
	for _, name := range []string{"draft_save", "publish", "account_identity"} {
		if err := s.resumeTool(ctx, p, name, nil, nil); !errors.Is(err, errResumeCapability) {
			t.Fatalf("disallowed call %s: %v", name, err)
		}
	}
	q = start("import")
	if q.Get("scope") != "read write" || strings.Contains(q.Get("scope"), "publish") {
		t.Fatalf("wrong escalation scopes: %v", q)
	}
	query.Set("state", q.Get("state"))
	query.Set("code", "write-code")
	wrongSubject.Store(true)
	if _, err := callback(p, query); !errors.Is(err, errResumeWrongOwner) {
		t.Fatalf("accepted a switched Resume AI account: %v", err)
	}
	wrongSubject.Store(false)
	view, err = s.resumeLinkStatus(ctx, p)
	if err != nil || !view.Linked || view.Status != "connected" || registrations.Load() != 1 || revocations.Load() != 1 {
		t.Fatalf("wrong account changed the existing link: %+v, %v", view, err)
	}
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		t.Fatal(err)
	}
	record, err := s.loadResumeLink(ctx, p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	record.Expires = time.Now().Add(-time.Second)
	if err := s.saveResumeLink(ctx, p, cfg, record); err != nil {
		t.Fatal(err)
	}
	if err := s.resumeTool(ctx, p, "workspace", nil, &workspace); err != nil || refreshes.Load() != 1 {
		t.Fatalf("refresh = %d, %v", refreshes.Load(), err)
	}
	q = start("select")
	query.Set("state", q.Get("state"))
	query.Set("code", "test-code")
	if _, err := callback(p, query); err != nil {
		t.Fatal(err)
	}
	view, _ = s.resumeLinkStatus(ctx, p)
	if err := s.confirmResumeLink(ctx, p, view.Challenge, "deny"); err != nil || revocations.Load() != 2 {
		t.Fatalf("denial failed to discard grant: %v", err)
	}
	if err := s.resumeLinkDisconnect(ctx, p); err != nil || revocations.Load() != 3 {
		t.Fatalf("disconnect failed to revoke grant: %v", err)
	}
	if err := s.resumeTool(ctx, p, "workspace", nil, &workspace); !errors.Is(err, errResumeReconnect) {
		t.Fatalf("remote work still executes after disconnect: %v", err)
	}
	view, err = s.resumeLinkStatus(ctx, p)
	if err != nil || view.Linked || view.Status != "disconnected" {
		t.Fatalf("disconnected view = %+v, %v", view, err)
	}
}
