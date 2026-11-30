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
	if !ok || skill.ID != "skl_fork" || !strings.Contains(skill.Body, "FORK-BODY") {
		t.Fatalf("got %#v", got["skill"])
	}
}
