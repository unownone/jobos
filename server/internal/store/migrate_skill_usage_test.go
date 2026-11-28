package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSchemaSQLDoesNotIndexSkillsLastUsedBeforeAlter(t *testing.T) {
	// Existing Neon/prod skills tables lack last_used_at until migrate() ALTERs.
	// Indexing in schemaSQL aborts the whole Exec with SQLSTATE 42703.
	if strings.Contains(schemaSQL, "CREATE INDEX IF NOT EXISTS skills_last_used_idx") {
		t.Fatal("schemaSQL must not create skills_last_used_idx; migrate() adds it after ALTER ADD COLUMN")
	}
}

// Reproduces prod migrate failure: existing skills table without last_used_at,
// then schemaSQL used to CREATE INDEX skills_last_used_idx before ALTER ADD.
func TestMigrateAddsSkillUsageOnLegacySkillsTable(t *testing.T) {
	raw := postgresTestURL(t)
	p := openIsolatedPostgres(t, raw)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Legacy shape: skills without use_count / last_used_at (pre-#63).
	_, err := p.pool.Exec(ctx, `
		CREATE TABLE skills (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL DEFAULT '',
			slug TEXT NOT NULL,
			name TEXT NOT NULL,
			kind TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT '',
			tags_json TEXT NOT NULL DEFAULT '[]',
			scope TEXT NOT NULL,
			owner_user_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			platform TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			origin TEXT NOT NULL DEFAULT '',
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`)
	if err != nil {
		t.Fatalf("seed legacy skills: %v", err)
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO skills (id, slug, name, kind, scope, status, created_at, updated_at)
		VALUES ('sk_legacy','legacy','Legacy','skill','shared','approved','t0','t0')`)
	if err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("Migrate on legacy skills table: %v", err)
	}

	var useCount int
	var lastUsed string
	err = p.pool.QueryRow(ctx, `SELECT use_count, last_used_at FROM skills WHERE id='sk_legacy'`).Scan(&useCount, &lastUsed)
	if err != nil {
		t.Fatalf("select usage columns: %v", err)
	}
	if useCount != 0 || lastUsed != "" {
		t.Fatalf("defaults: use_count=%d last_used_at=%q", useCount, lastUsed)
	}

	var skillUsesExists bool
	err = p.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'skill_uses'
		)`).Scan(&skillUsesExists)
	if err != nil || !skillUsesExists {
		t.Fatalf("skill_uses missing: exists=%v err=%v", skillUsesExists, err)
	}
}
