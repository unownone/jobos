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
	if strings.Contains(schemaSQL, "CREATE TABLE IF NOT EXISTS skill_uses") {
		t.Fatal("schemaSQL must not create skill_uses; goose 00002 owns that table")
	}
}

func seedLegacySkillsTable(t *testing.T, p *Postgres, ctx context.Context) {
	t.Helper()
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
}

func skillUsageSchemaPresent(t *testing.T, p *Postgres, ctx context.Context) (cols bool, usesTable bool, idx bool) {
	t.Helper()
	err := p.pool.QueryRow(ctx, `
		SELECT
			EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema() AND table_name = 'skills' AND column_name = 'use_count'
			)
			AND EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema() AND table_name = 'skills' AND column_name = 'last_used_at'
			),
			EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = current_schema() AND table_name = 'skill_uses'
			),
			EXISTS (
				SELECT 1 FROM pg_indexes
				WHERE schemaname = current_schema() AND indexname = 'skills_last_used_idx'
			)`).Scan(&cols, &usesTable, &idx)
	if err != nil {
		t.Fatalf("schema probe: %v", err)
	}
	return cols, usesTable, idx
}

// Reproduces prod migrate failure: existing skills table without last_used_at,
// then schemaSQL used to CREATE INDEX skills_last_used_idx before ALTER ADD.
func TestMigrateAddsSkillUsageOnLegacySkillsTable(t *testing.T) {
	raw := postgresTestURL(t)
	p := openIsolatedPostgres(t, raw)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	seedLegacySkillsTable(t, p, ctx)

	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("Migrate on legacy skills table: %v", err)
	}

	var useCount int
	var lastUsed string
	err := p.pool.QueryRow(ctx, `SELECT use_count, last_used_at FROM skills WHERE id='sk_legacy'`).Scan(&useCount, &lastUsed)
	if err != nil {
		t.Fatalf("select usage columns: %v", err)
	}
	if useCount != 0 || lastUsed != "" {
		t.Fatalf("defaults: use_count=%d last_used_at=%q", useCount, lastUsed)
	}

	cols, usesTable, idx := skillUsageSchemaPresent(t, p, ctx)
	if !cols || !usesTable || !idx {
		t.Fatalf("after up: cols=%v uses=%v idx=%v", cols, usesTable, idx)
	}
}

// TestMigrateSkillUsageUpDownRoundTrip proves the skill-usage migration is
// reversible on a real test DB: legacy → up → data → down → up again.
func TestMigrateSkillUsageUpDownRoundTrip(t *testing.T) {
	raw := postgresTestURL(t)
	p := openIsolatedPostgres(t, raw)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	seedLegacySkillsTable(t, p, ctx)

	// UP
	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	cols, usesTable, idx := skillUsageSchemaPresent(t, p, ctx)
	if !cols || !usesTable || !idx {
		t.Fatalf("after up: cols=%v uses=%v idx=%v", cols, usesTable, idx)
	}
	if err := p.RecordSkillUse(ctx, "acc1", "sk_legacy", "agent_1", "discovery", "2026-11-29T00:00:00Z"); err != nil {
		t.Fatalf("record use after up: %v", err)
	}
	var useCount int
	if err := p.pool.QueryRow(ctx, `SELECT use_count FROM skills WHERE id='sk_legacy'`).Scan(&useCount); err != nil {
		t.Fatalf("use_count after record: %v", err)
	}
	if useCount != 1 {
		t.Fatalf("use_count=%d want 1", useCount)
	}

	// Roll back through every version after the baseline so 00002's down runs.
	// Later migrations sit above it; one MigrateDown would only undo the latest.
	if err := p.MigrateDownTo(ctx, 1); err != nil {
		t.Fatalf("down to baseline: %v", err)
	}
	cols, usesTable, idx = skillUsageSchemaPresent(t, p, ctx)
	if cols || usesTable || idx {
		t.Fatalf("after down want all false: cols=%v uses=%v idx=%v", cols, usesTable, idx)
	}
	// Skills row must survive the down.
	var slug string
	if err := p.pool.QueryRow(ctx, `SELECT slug FROM skills WHERE id='sk_legacy'`).Scan(&slug); err != nil {
		t.Fatalf("skills row missing after down: %v", err)
	}
	if slug != "legacy" {
		t.Fatalf("slug=%q", slug)
	}

	// UP 00002 again
	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	cols, usesTable, idx = skillUsageSchemaPresent(t, p, ctx)
	if !cols || !usesTable || !idx {
		t.Fatalf("after second up: cols=%v uses=%v idx=%v", cols, usesTable, idx)
	}
	if err := p.pool.QueryRow(ctx, `SELECT use_count FROM skills WHERE id='sk_legacy'`).Scan(&useCount); err != nil {
		t.Fatalf("use_count after second up: %v", err)
	}
	if useCount != 0 {
		t.Fatalf("use_count after re-up=%d want 0 (usage table was dropped)", useCount)
	}
	if err := p.RecordSkillUse(ctx, "acc1", "sk_legacy", "agent_2", "apply", "2026-11-29T01:00:00Z"); err != nil {
		t.Fatalf("record use after second up: %v", err)
	}
}
