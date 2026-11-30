package httpapi

import "testing"

import "github.com/unownone/jobos/server/internal/store"

func TestPreferAccountSkillOverStarter(t *testing.T) {
	starter := store.Skill{ID: "skl_job-apply", AccountID: "shared", Scope: "shared", Body: "short"}
	fork := store.Skill{ID: "skl_fork", AccountID: "acc_a", Scope: "local", Body: "edited"}
	if !preferSkill(fork, starter) {
		t.Fatal("private fork should beat the starter catalog")
	}
	if preferSkill(starter, fork) {
		t.Fatal("starter catalog should not beat a private fork")
	}
	promoted := store.Skill{ID: "skl_promoted", AccountID: "acc_a", Scope: "shared", Body: "reviewed"}
	if !preferSkill(promoted, fork) {
		t.Fatal("account-shared skill should beat a local draft")
	}
}
