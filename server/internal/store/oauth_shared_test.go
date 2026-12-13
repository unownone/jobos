package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestConsumeOAuthCodeIsOneTimeAcrossConcurrentCallers(t *testing.T) {
	db := NewMemory()
	ctx := context.Background()
	code := OAuthCode{Hash: "code-hash", ClientID: "client", AccountID: "account", UserID: "user", Redirect: "http://127.0.0.1/cb", Challenge: "challenge", Scope: "jobos", ExpiresAt: "2030-01-01T00:00:00Z"}
	if err := db.SaveOAuthCode(ctx, code); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, rejected := 0, 0
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := db.ConsumeOAuthCode(ctx, code.Hash, "2029-01-01T00:00:00Z")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			} else if errors.Is(err, ErrNotFound) {
				rejected++
			} else {
				t.Errorf("consume code: %v", err)
			}
		}()
	}
	wg.Wait()
	if success != 1 || rejected != 1 {
		t.Fatalf("success=%d rejected=%d, want one of each", success, rejected)
	}
}

func TestRotateOAuthGrantReplayRevokesSharedGrant(t *testing.T) {
	db := NewMemory()
	ctx := context.Background()
	initial := OAuthGrant{ID: "grant", AccountID: "account", UserID: "user", ClientID: "client", ClientName: "test", Scope: "jobos", AccessHash: "old-access", RefreshHash: "old-refresh", AccessExpiresAt: "2030-01-01T00:00:00Z", RefreshExpiresAt: "2030-01-01T00:00:00Z"}
	if err := db.SaveOAuthGrant(ctx, initial); err != nil {
		t.Fatal(err)
	}
	rotated, replay, err := db.RotateOAuthGrant(ctx, "client", "old-refresh", OAuthGrant{AccessHash: "new-access", RefreshHash: "new-refresh", AccessExpiresAt: "2030-01-01T00:10:00Z", RefreshExpiresAt: "2030-02-01T00:00:00Z", LastUsedAt: "2029-01-01T00:00:00Z"}, "2029-01-01T00:00:00Z")
	if err != nil || replay {
		t.Fatalf("rotate: replay=%v err=%v", replay, err)
	}
	if rotated.ID != "grant" || rotated.RefreshHash != "new-refresh" || rotated.PreviousRefreshHash != "old-refresh" {
		t.Fatalf("rotated grant = %#v", rotated)
	}
	_, replay, err = db.RotateOAuthGrant(ctx, "client", "old-refresh", OAuthGrant{AccessHash: "ignored", RefreshHash: "ignored"}, "2029-01-01T00:00:01Z")
	if err != nil || !replay {
		t.Fatalf("replay: replay=%v err=%v", replay, err)
	}
	if _, err = db.OAuthGrantByAccessHash(ctx, "new-access", "2029-01-01T00:00:02Z"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked access lookup err=%v", err)
	}
}

func TestOAuthSharedOperationsPostgres(t *testing.T) {
	p := openIsolatedPostgres(t, postgresTestURL(t))
	ctx := context.Background()
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	clientID := fmt.Sprintf("oauth-client-%d", time.Now().UnixNano())
	if err := p.SaveOAuthClient(ctx, OAuthClient{ID: clientID, Name: "test", Redirects: []byte(`[]`), AuthMethod: "none", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.OAuthClient(ctx, clientID); err != nil {
		t.Fatalf("client lookup: %v", err)
	}
	code := OAuthCode{Hash: "one-time-code", ClientID: clientID, AccountID: "account", UserID: "user", Redirect: "http://127.0.0.1/cb", Challenge: "challenge", Scope: "jobos", ExpiresAt: "2030-01-01T00:00:00Z"}
	if err := p.SaveOAuthCode(ctx, code); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ConsumeOAuthCode(ctx, code.Hash, "2029-01-01T00:00:00Z"); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if _, err := p.ConsumeOAuthCode(ctx, code.Hash, "2029-01-01T00:00:01Z"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second consume err=%v", err)
	}
	grant := OAuthGrant{ID: "oauth-grant", AccountID: "account", UserID: "user", ClientID: clientID, ClientName: "test", Scope: "jobos", AccessHash: "access-old", RefreshHash: "refresh-old", AccessExpiresAt: "2030-01-01T00:00:00Z", RefreshExpiresAt: "2030-02-01T00:00:00Z"}
	if err := p.SaveOAuthGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	rotated, replay, err := p.RotateOAuthGrant(ctx, clientID, "refresh-old", OAuthGrant{AccessHash: "access-new", RefreshHash: "refresh-new", AccessExpiresAt: "2030-01-01T00:10:00Z", RefreshExpiresAt: "2030-02-01T00:10:00Z", LastUsedAt: "2029-01-01T00:00:00Z"}, "2029-01-01T00:00:00Z")
	if err != nil || replay || rotated.RefreshHash != "refresh-new" {
		t.Fatalf("rotate: grant=%+v replay=%v err=%v", rotated, replay, err)
	}
	if _, err = p.OAuthGrantByAccessHash(ctx, "access-new", "2029-01-01T00:00:01Z"); err != nil {
		t.Fatalf("access lookup: %v", err)
	}
	_, replay, err = p.RotateOAuthGrant(ctx, clientID, "refresh-old", OAuthGrant{}, "2029-01-01T00:00:02Z")
	if err != nil || !replay {
		t.Fatalf("refresh replay: replay=%v err=%v", replay, err)
	}
	if _, err = p.OAuthGrantByAccessHash(ctx, "access-new", "2029-01-01T00:00:03Z"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked access lookup err=%v", err)
	}
}
