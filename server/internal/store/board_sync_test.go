package store

import (
	"context"
	"testing"
	"time"
)

func TestBoardSyncOutboxPostgres(t *testing.T) {
	p := openIsolatedPostgres(t, postgresTestURL(t))
	ctx := context.Background()
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if err := p.CreateFirebaseAccount(ctx, Account{ID: "bs-account", Username: "bs"}, User{ID: "bs-user", AccountID: "bs-account", Kind: "admin", Email: "bs@example.com", CreatedAt: stamp}, "bs-project:uid", true); err != nil {
		t.Fatal(err)
	}
	items, err := p.PendingBoardSync(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Revision != 1 || items[0].UID != "bs-project:uid" {
		t.Fatalf("initial sync=%+v", items)
	}
	job := Job{AccountID: "bs-account", ID: "j", Company: "co", Title: "title", Status: "open", CreatedAt: stamp, UpdatedAt: stamp}
	if err := p.SaveJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if leased, err := p.PendingBoardSync(ctx, 10); err != nil || len(leased) != 0 {
		t.Fatalf("duplicate lease: %v %v", leased, err)
	}
	if err := p.AckBoardSync(ctx, "bs-account", 1); err != nil {
		t.Fatal(err)
	}
	items, err = p.PendingBoardSync(ctx, 10)
	if err != nil || len(items) != 1 || items[0].Revision != 2 {
		t.Fatalf("stale ack erased update: %+v err=%v", items, err)
	}
	if err := p.AckBoardSync(ctx, "bs-account", 2); err != nil {
		t.Fatal(err)
	}
	items, err = p.PendingBoardSync(ctx, 10)
	if err != nil || len(items) != 0 {
		t.Fatalf("ack pending=%+v err=%v", items, err)
	}

	if err := p.SaveJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	items, err = p.PendingBoardSync(ctx, 10)
	if err != nil || len(items) != 1 || items[0].Revision != 3 {
		t.Fatalf("revision reset: %v %v", items, err)
	}
}
