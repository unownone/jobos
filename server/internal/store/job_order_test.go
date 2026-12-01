package store

import (
	"context"
	"strings"
	"testing"
)

func TestListJobsPostedAtDescPutsEmptyLast(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	rows := []Job{
		{AccountID: "a", ID: "old", Company: "A", Title: "T", Status: "apply_ready", PostedAt: "2026-10-01T00:00:00Z", UpdatedAt: "2026-11-30T00:00:00Z"},
		{AccountID: "a", ID: "new", Company: "B", Title: "T", Status: "apply_ready", PostedAt: "2026-11-20T00:00:00Z", UpdatedAt: "2026-11-01T00:00:00Z"},
		{AccountID: "a", ID: "none", Company: "C", Title: "T", Status: "apply_ready", PostedAt: "", UpdatedAt: "2026-11-29T00:00:00Z"},
	}
	for _, row := range rows {
		if err := m.SaveJob(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	got, matched, _, err := m.ListJobs(ctx, JobFilter{AccountID: "a", Sort: "posted_at", Dir: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	if matched != 3 {
		t.Fatalf("matched %d", matched)
	}
	var ids []string
	for _, row := range got {
		ids = append(ids, row.ID)
	}
	if strings.Join(ids, ",") != "new,old,none" {
		t.Fatalf("order %v", ids)
	}
	sql := jobOrderSQL(JobFilter{Sort: "posted_at", Dir: "desc"})
	if !strings.Contains(sql, "posted_at = ''") || !strings.Contains(sql, "posted_at DESC") {
		t.Fatal(sql)
	}
}
