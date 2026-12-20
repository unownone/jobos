package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
)

func TestToolGetSkillPrefersAccountFork(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := store.NewMemory()
	srv := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	ctx := context.Background()
	if n := srv.Seed(ctx); n < 1 {
		t.Fatalf("seeded %d", n)
	}
	if err := db.CreateAccount(ctx, store.Account{ID: "acc_a", Username: "ada"}, store.User{
		ID: "usr_a", AccountID: "acc_a", Kind: "agent", Track: "discovery", DisplayName: "ada",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSkill(ctx, store.Skill{
		ID: "skl_fork", AccountID: "acc_a", OwnerID: "usr_a", Slug: "job-discovery",
		Name: "Job discovery", Scope: "local", Status: "draft", Body: "FORK-BODY",
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	got, err := srv.toolGetSkill(c, agentflow.Grant{AccountID: "acc_a", UserID: "usr_a"}, "job-discovery")
	if err != nil {
		t.Fatal(err)
	}
	skill, ok := got["skill"].(store.Skill)
	if !ok || skill.ID != "skl_fork" || !strings.Contains(skill.Body, "FORK-BODY") || !strings.Contains(skill.Body, "Run brief") {
		t.Fatalf("got %#v", got["skill"])
	}
	if _, ok := got["intake"].(string); !ok {
		t.Fatal("missing intake")
	}
}

func TestResumeTailorSkillIsSeededAndReadable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := store.NewMemory()
	srv := New(config.Config{}, db, blob.NewMemory(), cache.NewMemory(), realtime.New())
	if n := srv.Seed(ctx); n < 1 {
		t.Fatalf("seeded %d", n)
	}
	if err := db.CreateAccount(ctx, store.Account{ID: "acc_resume", Username: "resume"}, store.User{
		ID: "usr_resume", AccountID: "acc_resume", Kind: "agent", Track: "apply", DisplayName: "resume-agent",
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	got, err := srv.toolReadSkill(c, agentflow.Grant{AccountID: "acc_resume", UserID: "usr_resume"}, agentflow.AgentSession{Track: "apply", Label: "resume-agent"}, "resume-tailor")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := got["body"].(string)
	if got["slug"] != "resume-tailor" || !strings.Contains(body, "candidate-selected") {
		t.Fatalf("resume-tailor is not readable via read_skill: %#v", got)
	}
}

func TestReadSkillFillsBriefFromProfile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := store.NewMemory()
	blobs := blob.NewMemory()
	srv := New(config.Config{}, db, blobs, cache.NewMemory(), realtime.New())
	ctx := context.Background()
	if err := db.SaveSkill(ctx, store.Skill{
		ID: "skl_job-apply", AccountID: "shared", Slug: "job-apply", Name: "Job apply",
		Role: "apply", Scope: "shared", Status: "approved", Body: "Submit from the packet.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateAccount(ctx, store.Account{ID: "acc_a", Username: "ada"}, store.User{
		ID: "usr_a", AccountID: "acc_a", Kind: "agent", Track: "apply", DisplayName: "ada",
	}); err != nil {
		t.Fatal(err)
	}
	profile := "identity:\n  timezone: Asia/Kolkata\ntarget:\n  titles:\n    - Staff Engineer\n  locations:\n    - India\nconstraints:\n  max_applies_per_day: 3\n"
	if err := blobs.Put(ctx, "acc_a", "candidate.yaml", []byte(profile), "text/yaml", "candidate.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveMemory(ctx, store.MemoryItem{
		ID: "mem_1", AccountID: "acc_a", Pod: "common", Kind: "preference", Title: "Countries",
		Body: "India only", Importance: "2", CreatedAt: "2026-12-01T00:00:00Z", UpdatedAt: "2026-12-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	got, err := srv.toolReadSkill(c, agentflow.Grant{AccountID: "acc_a", UserID: "usr_a"}, agentflow.AgentSession{Track: "application"}, "job-apply")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := got["body"].(string)
	for _, want := range []string{"Run brief", "Staff Engineer", "India", "up to 3 applies today", "Countries: India only", "Submit from the packet."} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q\n%s", want, body)
		}
	}
}
