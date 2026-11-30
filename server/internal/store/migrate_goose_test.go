package store

import (
	"database/sql"
	"io/fs"
	"testing"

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
	if len(got) != 2 {
		t.Fatalf("got %d sources, want 2", len(got))
	}
	if got[0].Version != 1 || got[0].Type != goose.TypeGo {
		t.Fatalf("want go v1, got %+v", got[0])
	}
	if got[1].Version != 2 || got[1].Type != goose.TypeGo {
		t.Fatalf("want go v2, got %+v", got[1])
	}
}
