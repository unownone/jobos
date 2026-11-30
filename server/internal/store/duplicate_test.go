package store

import (
	"context"
	"testing"
)

func TestFindDuplicateKeepsDistinctApplyURLs(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	if err := m.SaveJob(ctx, Job{
		AccountID: "a", ID: "one", Company: "Acme", Title: "Engineer", Location: "Remote",
		ApplyURL: "https://jobs.example/1", URL: "https://board.example/1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveJob(ctx, Job{
		AccountID: "a", ID: "bare", Company: "Beta", Title: "Engineer", Location: "Remote",
		URL: "https://board.example/bare",
	}); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := m.FindDuplicate(ctx, "a", "https://jobs.example/2", "Acme", "Engineer", "Remote"); err != nil || ok {
		t.Fatalf("distinct apply urls merged: ok=%v err=%v", ok, err)
	}
	job, ok, err := m.FindDuplicate(ctx, "a", "https://jobs.example/1", "Other", "Role", "NYC")
	if err != nil || !ok || job.ID != "one" {
		t.Fatalf("same apply url should dedup: ok=%v id=%s err=%v", ok, job.ID, err)
	}
	job, ok, err = m.FindDuplicate(ctx, "a", "", "Acme", "Engineer", "Remote")
	if err != nil || !ok || job.ID != "one" {
		t.Fatalf("name fallback when incoming apply url is empty: ok=%v id=%s err=%v", ok, job.ID, err)
	}
	job, ok, err = m.FindDuplicate(ctx, "a", "https://jobs.example/9", "Beta", "Engineer", "Remote")
	if err != nil || !ok || job.ID != "bare" {
		t.Fatalf("name fallback when stored apply url is empty: ok=%v id=%s err=%v", ok, job.ID, err)
	}
	job, ok, err = m.FindDuplicate(ctx, "a", "https://board.example/bare", "Elsewhere", "Other", "Austin")
	if err != nil || !ok || job.ID != "bare" {
		t.Fatalf("listing url matches a row with no apply url: ok=%v id=%s err=%v", ok, job.ID, err)
	}
	if _, ok, err = m.FindDuplicate(ctx, "a", "https://board.example/1", "Elsewhere", "Other", "Austin"); err != nil || ok {
		t.Fatalf("listing url must not override a different apply url: ok=%v err=%v", ok, err)
	}
}
