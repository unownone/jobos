package store

import (
	"context"
	"testing"
	"time"
)

func TestListingExpiry(t *testing.T) {
	ctx := context.Background()
	db := NewMemory()
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	j := Job{AccountID: "a", ID: "one", Status: "apply_ready", CreatedAt: at.Format(time.RFC3339)}
	j.SetExpiry(at)
	if j.ExpiresAt != "2030-01-15T00:00:00Z" || j.Freshness != "fresh" {
		t.Fatal(j)
	}
	j.PostedAt = "2029-12-03T00:00:00Z"
	j.SetExpiry(at)
	if j.Freshness != "expiring" || j.ExpirySource != "posted" {
		t.Fatal(j)
	}
	j.ApplyPacket = []byte(`{"deadline":"2030-01-02"}`)
	j.SetExpiry(at)
	if j.ExpiresAt != "2030-01-03T00:00:00Z" || j.Freshness != "expiring" {
		t.Fatal(j)
	}
	db.SaveJob(ctx, j)
	j.ID = "two"
	j.Status = "applied"
	db.SaveJob(ctx, j)
	db.SaveQueue(ctx, QueueItem{ID: "q", AccountID: "a", JobID: "one", Status: "open", Kind: "discovery.packet"})
	at = at.Add(48 * time.Hour)
	for i := 0; i < 2; i++ {
		db.ExpireJobs(ctx, at)
	}
	one, _ := db.Job(ctx, "a", "one")
	two, _ := db.Job(ctx, "a", "two")
	q, _ := db.QueueByID(ctx, "a", "q")
	events, _ := db.ListEvents(ctx, "a", "", 10)
	if one.Status != "expired" || two.Status != "applied" || q.Status != "dead" || len(events) != 1 || events[0].FromStatus != "apply_ready" {
		t.Fatal(one, two, q, events)
	}
}
