package store

import (
	"context"
	"testing"
)

func TestMemoryRecordSkillUseAndFilter(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	sk := Skill{
		ID: "sk_demo", AccountID: "acc1", Slug: "job-apply", Name: "job-apply",
		Kind: "skill", Scope: "shared", Status: "approved", Tags: []byte(`["apply"]`),
		Body: "# apply", Version: 1, CreatedAt: "t0", UpdatedAt: "t0",
	}
	if err := m.SaveSkill(ctx, sk); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordSkillUse(ctx, "acc1", "sk_demo", "agent_1", "discovery", "2026-11-29T01:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordSkillUse(ctx, "acc1", "sk_demo", "agent_1", "discovery", "2026-11-29T02:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordSkillUse(ctx, "acc1", "sk_demo", "agent_2", "apply", "2026-11-29T03:00:00Z"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Skill(ctx, "sk_demo")
	if err != nil {
		t.Fatal(err)
	}
	if got.UseCount != 3 {
		t.Fatalf("UseCount=%d want 3", got.UseCount)
	}
	if got.LastUsedAt != "2026-11-29T03:00:00Z" {
		t.Fatalf("LastUsedAt=%q", got.LastUsedAt)
	}
	uses, err := m.ListSkillUses(ctx, "acc1", "sk_demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(uses) != 2 {
		t.Fatalf("uses=%d want 2", len(uses))
	}
	used, total, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: "acc1", Used: "used", Query: "apply"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(used) != 1 || used[0].ID != "sk_demo" {
		t.Fatalf("used filter: total=%d rows=%v", total, used)
	}
	unused, totalUnused, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: "acc1", Used: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	if totalUnused != 0 || len(unused) != 0 {
		t.Fatalf("unused filter: total=%d rows=%v", totalUnused, unused)
	}
}
