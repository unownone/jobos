package store

import (
	"context"
	"errors"
	"testing"
)

func TestSkillSlugUniquePerAccountOwner(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	starter := Skill{ID: "skl_job-discovery", AccountID: "shared", OwnerID: "", Slug: "job-discovery", Scope: "shared", Status: "approved"}
	if err := m.SaveSkill(ctx, starter); err != nil {
		t.Fatal(err)
	}
	ada := starter
	ada.ID = "skl_ada"
	ada.AccountID = "acc_a"
	ada.OwnerID = "usr_ada"
	ada.Scope = "local"
	ada.Status = "draft"
	if err := m.SaveSkill(ctx, ada); err != nil {
		t.Fatal(err)
	}
	bob := ada
	bob.ID = "skl_bob"
	bob.AccountID = "acc_b"
	bob.OwnerID = "usr_bob"
	if err := m.SaveSkill(ctx, bob); err != nil {
		t.Fatal(err)
	}
	teammate := ada
	teammate.ID = "skl_teammate"
	teammate.OwnerID = "usr_teammate"
	if err := m.SaveSkill(ctx, teammate); err != nil {
		t.Fatal(err)
	}
	dup := ada
	dup.ID = "skl_dup"
	dup.Slug = "Job-Discovery"
	if err := m.SaveSkill(ctx, dup); !errors.Is(err, ErrConflict) {
		t.Fatalf("same owner slug: %v", err)
	}
	ada.Body = "edited"
	if err := m.SaveSkill(ctx, ada); err != nil {
		t.Fatal(err)
	}
	blank := Skill{ID: "skl_blank_1", AccountID: "acc_a", OwnerID: "usr_ada", Slug: " "}
	blank2 := blank
	blank2.ID = "skl_blank_2"
	if err := m.SaveSkill(ctx, blank); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveSkill(ctx, blank2); err != nil {
		t.Fatal(err)
	}
}
