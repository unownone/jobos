package store

import (
	"context"
	"testing"
)

func TestListSkillsFilteredPaginationAndStatus(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	for i, name := range []string{"alpha", "beta", "gamma"} {
		status := "approved"
		if i == 2 {
			status = "draft"
		}
		if err := m.SaveSkill(ctx, Skill{
			ID: "sk_" + name, AccountID: "acc", Slug: name, Name: name,
			Kind: "skill", Scope: "shared", Status: status, Tags: []byte(`["source"]`),
			Body: "body", Version: 1, CreatedAt: "t0", UpdatedAt: "t0",
		}); err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: "acc", Status: "approved", Limit: 1, Offset: 0, Sort: "name"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("total=%d want 2 approved", total)
	}
	if len(page) != 1 || page[0].Name != "alpha" {
		t.Fatalf("page=%v", page)
	}
	page2, _, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: "acc", Status: "approved", Limit: 1, Offset: 1, Sort: "name"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 1 || page2[0].Name != "beta" {
		t.Fatalf("page2=%v", page2)
	}
	other, totalOther, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: "other", Status: "approved"})
	if err != nil {
		t.Fatal(err)
	}
	if totalOther != 0 || len(other) != 0 {
		t.Fatalf("other account saw %d skills", totalOther)
	}
	if err := m.SaveSkill(ctx, Skill{
		ID: "sk_starter", AccountID: "shared", Slug: "starter", Name: "starter",
		Kind: "skill", Scope: "shared", Status: "approved", Tags: []byte(`["source"]`),
		Body: "catalog", Version: 1,
	}); err != nil {
		t.Fatal(err)
	}
	both, totalBoth, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: "other", Status: "approved"})
	if err != nil {
		t.Fatal(err)
	}
	if totalBoth != 1 || len(both) != 1 || both[0].ID != "sk_starter" {
		t.Fatalf("starter visibility: total=%d rows=%v", totalBoth, both)
	}
}
