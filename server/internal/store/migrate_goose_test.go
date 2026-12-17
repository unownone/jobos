package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestGooseMigrationSources(t *testing.T) {
	db, err := sql.Open("pgx", "postgresql://unused/unused")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fsys, err := fs.Sub(sqlMigrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	got := provider.ListSources()
	if len(got) != 16 {
		t.Fatalf("got %d sources, want 16", len(got))
	}
	if got[0].Version != 1 || got[0].Type != goose.TypeGo {
		t.Fatalf("want go v1, got %+v", got[0])
	}
	if got[1].Version != 2 || got[1].Type != goose.TypeGo {
		t.Fatalf("want go v2, got %+v", got[1])
	}
	if got[2].Version != 3 || got[2].Type != goose.TypeSQL {
		t.Fatalf("want sql v3, got %+v", got[2])
	}
	if got[3].Version != 4 || got[3].Type != goose.TypeSQL {
		t.Fatalf("want sql v4, got %+v", got[3])
	}
	if got[4].Version != 5 || got[4].Type != goose.TypeSQL {
		t.Fatalf("want sql v5, got %+v", got[4])
	}
	if got[5].Version != 6 || got[5].Type != goose.TypeSQL {
		t.Fatalf("want sql v6, got %+v", got[5])
	}
	if got[6].Version != 7 || got[6].Type != goose.TypeSQL {
		t.Fatalf("want sql v7, got %+v", got[6])
	}
	if got[7].Version != 8 || got[7].Type != goose.TypeSQL {
		t.Fatalf("want sql v8, got %+v", got[7])
	}
	if got[8].Version != 9 || got[8].Type != goose.TypeSQL {
		t.Fatalf("want sql v9, got %+v", got[8])
	}
	if got[9].Version != 10 || got[9].Type != goose.TypeSQL {
		t.Fatalf("want sql v10, got %+v", got[9])
	}
}

// Exercise forward and reverse migrations only inside a fresh schema in a
// disposable local PostgreSQL cluster. Never use the application's DATABASE_URL.
func TestWorkflowUpgradeLegacy(t *testing.T) {
	socket := os.Getenv("JOBOS_TEST_SOCKET")
	if socket == "" {
		t.Skip("requires disposable local cluster")
	}
	if !filepath.IsAbs(socket) || !strings.HasPrefix(socket, "/tmp/") || strings.ContainsAny(socket, " \t\n'") {
		t.Fatal("expected a local test socket")
	}
	ctx := context.Background()
	dsn := "host=" + socket + " port=25439 user=jobos dbname=postgres sslmode=disable client_encoding=UTF8"
	root, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("workflow_test_%d", time.Now().UnixNano())
	if _, err = root.pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer root.pool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	db, err := OpenPostgres(ctx, dsn+" search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.withGoose(func(p *goose.Provider) error { _, err := p.UpTo(ctx, 10); return err }); err != nil {
		t.Fatal(err)
	}
	j := Job{ID: "legacy", AccountID: "fixture", Status: "shortlisted", Notes: "historical note", Company: "Fixture", Title: "Engineer", CreatedAt: "2026-01-01", UpdatedAt: "2026-01-01"}
	if err = db.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func(context.Context) error{db.Migrate, db.Migrate, func(ctx context.Context) error { return db.MigrateDownTo(ctx, 10) }, db.Migrate} {
		if err = step(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := db.Job(ctx, j.AccountID, j.ID)
		if err != nil || got.Notes != j.Notes || got.Status != j.Status {
			t.Fatal(got, err)
		}
	}

	// The migrated database must preserve password accounts and their IDs.
	a := Account{ID: "fa", Username: "owner", PasswordHash: "existing"}
	u := User{ID: "fu", AccountID: a.ID, Kind: "admin"}
	if err := db.CreateAccount(ctx, a, u); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkFirebase(ctx, u.ID, "project:owner", "owner@example.org"); err != nil {
		t.Fatal(err)
	}
	gotA, gotU, err := db.FirebaseUser(ctx, "project:owner")
	if err != nil || gotA.ID != a.ID || gotA.PasswordHash != a.PasswordHash || gotU.ID != u.ID || gotU.Email != "owner@example.org" {
		t.Fatal("linked account changed", err)
	}
	b := Account{ID: "fb", Username: "second"}
	v := User{ID: "fv", AccountID: b.ID, Kind: "admin", Email: "other@example.org"}
	if err := db.CreateFirebaseAccount(ctx, b, v, "project:new", false); !errors.Is(err, ErrSignupClosed) {
		t.Fatal("expected closed signup", err)
	}
	if err := db.CreateFirebaseAccount(ctx, b, v, "project:owner", true); !errors.Is(err, ErrConflict) {
		t.Fatal("expected identity conflict", err)
	}
	if err := db.CreateFirebaseAccount(ctx, b, v, "project:new", true); err != nil {
		t.Fatal("failed creation after rollback", err)
	}
}
