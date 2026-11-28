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
}
