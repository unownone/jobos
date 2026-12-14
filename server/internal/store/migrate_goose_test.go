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
	if len(got) != 10 {
		t.Fatalf("got %d sources, want 10", len(got))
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
