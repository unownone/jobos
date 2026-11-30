package store

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPythonLeftoverMigrationKeepsHubBlobs(t *testing.T) {
	raw, err := os.ReadFile("migrations/00008_drop_python_leftovers.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	up, down, ok := strings.Cut(sql, "-- +goose Down")
	if !ok {
		t.Fatal("missing goose down section")
	}
	for _, needle := range []string{
		"DROP TABLE IF EXISTS secrets_meta",
		"DROP TABLE IF EXISTS message_reads",
		"DROP TABLE IF EXISTS mcp_oauth_clients",
		"DROP TABLE IF EXISTS mcp_auth_codes",
		"DROP TABLE IF EXISTS mcp_grants",
		"DROP TABLE IF EXISTS mcp_spent_refreshes",
		"DROP TABLE IF EXISTS agent_sessions",
		"DROP TABLE IF EXISTS agent_loops",
		"DROP TABLE IF EXISTS agent_uses",
		"DROP TABLE IF EXISTS agent_steers",
		"DROP COLUMN IF EXISTS body_md",
		"DROP COLUMN IF EXISTS payload_json",
		"DROP COLUMN IF EXISTS submitted_by",
		"DROP COLUMN IF EXISTS card_url",
		"DROP COLUMN IF EXISTS context_id",
		"DROP COLUMN IF EXISTS connected_at",
		"DROP COLUMN IF EXISTS tracks_json",
		"DROP COLUMN IF EXISTS recording_id",
		"bootstrap.used",
		"presence_account_user_uidx",
	} {
		if !strings.Contains(up, needle) {
			t.Fatalf("up migration missing %q", needle)
		}
	}
	for _, kept := range []string{
		"DROP TABLE IF EXISTS hub_blobs",
		"DROP TABLE IF EXISTS hub_kv",
		"DROP TABLE IF EXISTS skills",
		"DROP TABLE IF EXISTS jobs",
		"DROP TABLE IF EXISTS memory_items",
		"DROP TABLE IF EXISTS oauth_grants",
		"DROP TABLE IF EXISTS skill_uses",
	} {
		if strings.Contains(up, kept) {
			t.Fatalf("up migration must not contain %q", kept)
		}
	}
	memAt := strings.Index(up, "ALTER TABLE memory_items")
	if memAt < 0 {
		t.Fatal("up migration missing memory_items alter")
	}
	mem := up[memAt:]
	semi := strings.Index(mem, ";")
	if semi < 0 {
		t.Fatal("memory_items alter is not terminated")
	}
	mem = mem[:semi]
	if strings.Contains(mem, "content_hash") {
		t.Fatal("memory_items.content_hash is still read by the API")
	}
	if !strings.Contains(down, "CREATE TABLE IF NOT EXISTS secrets_meta") {
		t.Fatal("down migration should recreate an empty secrets_meta")
	}
}

func TestMigrateDropsPythonLeftoversAndKeepsCopiedValues(t *testing.T) {
	raw := postgresTestURL(t)
	p := openIsolatedPostgres(t, raw)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	seedPythonLeftovers(t, p, ctx)

	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	if !tableExists(t, p, ctx, "hub_blobs") {
		t.Fatal("hub_blobs was dropped; it can still hold pre-blob-driver files")
	}
	var blobKey string
	if err := p.pool.QueryRow(ctx, `SELECT key FROM hub_blobs WHERE account_id='acc1'`).Scan(&blobKey); err != nil {
		t.Fatalf("hub_blobs row: %v", err)
	}
	if blobKey != "candidate.yaml" {
		t.Fatalf("hub_blobs key=%q", blobKey)
	}

	for _, gone := range []string{
		"secrets_meta", "message_reads", "mcp_oauth_clients", "mcp_auth_codes",
		"mcp_grants", "mcp_spent_refreshes", "agent_sessions", "agent_loops",
		"agent_uses", "agent_steers",
	} {
		if tableExists(t, p, ctx, gone) {
			t.Fatalf("table %s still exists", gone)
		}
	}
	used, err := p.GetKV(ctx, "bootstrap.used")
	if err != nil || used != "1" {
		t.Fatalf("bootstrap.used=%q err=%v", used, err)
	}

	assertNoColumn(t, p, ctx, "skills", "body_md")
	assertNoColumn(t, p, ctx, "skills", "reproducible")
	assertNoColumn(t, p, ctx, "skills", "content_hash")
	assertNoColumn(t, p, ctx, "skill_recordings", "payload_json")
	assertNoColumn(t, p, ctx, "skill_recordings", "submitted_by")
	assertNoColumn(t, p, ctx, "mcps", "content_hash")
	assertNoColumn(t, p, ctx, "accounts", "tracks_json")
	assertNoColumn(t, p, ctx, "token_burn", "duration_ms")
	assertNoColumn(t, p, ctx, "memory_items", "recording_id")
	assertNoColumn(t, p, ctx, "presence", "connected_at")
	assertNoColumn(t, p, ctx, "a2a_peers", "card_url")
	assertNoColumn(t, p, ctx, "a2a_tasks", "context_id")
	if !columnExists(t, p, ctx, "memory_items", "content_hash") {
		t.Fatal("dropped memory_items.content_hash")
	}
	if !columnExists(t, p, ctx, "skills", "body") || !columnExists(t, p, ctx, "skills", "version") {
		t.Fatal("dropped a live skills column")
	}

	var body, username, peerURL, payload, hash, tool string
	var submitter string
	if err := p.pool.QueryRow(ctx, `SELECT body FROM skills WHERE id='sk_old'`).Scan(&body); err != nil {
		t.Fatalf("skill body: %v", err)
	}
	if body != "# playbook" {
		t.Fatalf("skill body=%q", body)
	}
	if err := p.pool.QueryRow(ctx, `SELECT body, submitter_user_id FROM skill_recordings WHERE id='rec1'`).Scan(&body, &submitter); err != nil {
		t.Fatalf("recording: %v", err)
	}
	if body != "# recorded" || submitter != "usr_bot" {
		t.Fatalf("recording body=%q submitter=%q", body, submitter)
	}
	if err := p.pool.QueryRow(ctx, `SELECT username FROM accounts WHERE id='acc1'`).Scan(&username); err != nil {
		t.Fatalf("account: %v", err)
	}
	if username != "ada" {
		t.Fatalf("username=%q", username)
	}
	if err := p.pool.QueryRow(ctx, `SELECT url FROM a2a_peers WHERE id='peer1'`).Scan(&peerURL); err != nil {
		t.Fatalf("peer: %v", err)
	}
	if peerURL != "https://peer.example/card" {
		t.Fatalf("peer url=%q", peerURL)
	}
	if err := p.pool.QueryRow(ctx, `SELECT payload_json FROM a2a_tasks WHERE id='task1'`).Scan(&payload); err != nil {
		t.Fatalf("task: %v", err)
	}
	if payload != `{"kind":"old"}` {
		t.Fatalf("payload=%q", payload)
	}
	var merged, resultOnly bool
	if err := p.pool.QueryRow(ctx, `
		SELECT payload_json::jsonb = jsonb_build_object(
			'request', '{"q":1}'::jsonb,
			'result', '{"done":true,"artifact":"notes"}'::jsonb
		)
		FROM a2a_tasks WHERE id='task_done'`).Scan(&merged); err != nil {
		t.Fatalf("merged task: %v", err)
	}
	if !merged {
		t.Fatal("completed task dropped result_json")
	}
	if err := p.pool.QueryRow(ctx, `SELECT payload_json = '{"done":true}' FROM a2a_tasks WHERE id='task_result'`).Scan(&resultOnly); err != nil {
		t.Fatalf("result-only task: %v", err)
	}
	if !resultOnly {
		t.Fatal("result-only task payload was not kept")
	}
	if err := p.pool.QueryRow(ctx, `SELECT content_hash FROM memory_items WHERE id='mem1'`).Scan(&hash); err != nil {
		t.Fatalf("memory: %v", err)
	}
	if hash != "h1" {
		t.Fatalf("content_hash=%q", hash)
	}
	if err := p.pool.QueryRow(ctx, `SELECT tool_name FROM token_burn WHERE account_id='acc1'`).Scan(&tool); err != nil {
		t.Fatalf("burn: %v", err)
	}
	if tool != "search" {
		t.Fatalf("tool=%q", tool)
	}
	var statusIdx bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='idx_jobs_status')`).Scan(&statusIdx); err != nil {
		t.Fatal(err)
	}
	if statusIdx {
		t.Fatal("duplicate idx_jobs_status still exists")
	}
	var goIdx bool
	if err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_account_status_idx')`).Scan(&goIdx); err != nil {
		t.Fatal(err)
	}
	if !goIdx {
		t.Fatal("jobs_account_status_idx missing")
	}

	if err := p.SavePresence(ctx, Presence{AccountID: "acc1", UserID: "usr_1", Status: "working", LastBeat: "t1", UserAgent: "test"}); err != nil {
		t.Fatalf("presence upsert: %v", err)
	}
	if err := p.SavePeer(ctx, Peer{ID: "peer2", AccountID: "acc1", Name: "Other", URL: "https://other.example", CreatedAt: "t1"}); err != nil {
		t.Fatalf("insert peer: %v", err)
	}
	if err := p.SaveTask(ctx, Task{ID: "task2", AccountID: "acc1", Track: "find", State: "working", Payload: []byte(`{"n":2}`), CreatedAt: "t1"}); err != nil {
		t.Fatalf("insert task: %v", err)
	}

	if err := p.MigrateDown(ctx); err != nil {
		t.Fatalf("down: %v", err)
	}
	if !tableExists(t, p, ctx, "secrets_meta") || !tableExists(t, p, ctx, "agent_loops") {
		t.Fatal("down did not recreate dropped tables")
	}
	var secretRows int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM secrets_meta`).Scan(&secretRows); err != nil {
		t.Fatal(err)
	}
	if secretRows != 0 {
		t.Fatalf("down restored secrets_meta rows: %d", secretRows)
	}
	if err := p.pool.QueryRow(ctx, `SELECT body FROM skills WHERE id='sk_old'`).Scan(&body); err != nil {
		t.Fatalf("body after down: %v", err)
	}
	if body != "# playbook" {
		t.Fatalf("body after down=%q", body)
	}
	if !columnExists(t, p, ctx, "skills", "body_md") {
		t.Fatal("down did not add body_md back")
	}

	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if tableExists(t, p, ctx, "secrets_meta") || columnExists(t, p, ctx, "skills", "body_md") {
		t.Fatal("second up left a python leftover in place")
	}
	if err := p.pool.QueryRow(ctx, `SELECT body FROM skills WHERE id='sk_old'`).Scan(&body); err != nil {
		t.Fatalf("body after second up: %v", err)
	}
	if body != "# playbook" {
		t.Fatalf("body after second up=%q", body)
	}
	if err := p.pool.QueryRow(ctx, `SELECT url FROM a2a_peers WHERE id='peer1'`).Scan(&peerURL); err != nil {
		t.Fatalf("peer after second up: %v", err)
	}
	if peerURL != "https://peer.example/card" {
		t.Fatalf("peer url after second up=%q", peerURL)
	}
}

func seedPythonLeftovers(t *testing.T, p *Postgres, ctx context.Context) {
	t.Helper()
	_, err := p.pool.Exec(ctx, `
		CREATE TABLE accounts (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL,
			tracks_json TEXT NOT NULL DEFAULT '[]'
		);
		INSERT INTO accounts (id, username, password_hash, created_at, tracks_json)
		VALUES ('acc1', 'Ada', 'hash', 't0', '["discovery"]');

		CREATE TABLE skills (
			account_id TEXT NOT NULL,
			id TEXT NOT NULL,
			slug TEXT NOT NULL,
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'skill',
			role TEXT NOT NULL,
			scope TEXT NOT NULL DEFAULT 'shared',
			body_md TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			reproducible INTEGER NOT NULL DEFAULT 1,
			version INTEGER NOT NULL DEFAULT 1,
			status TEXT NOT NULL DEFAULT 'approved',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (account_id, id)
		);
		INSERT INTO skills (account_id, id, slug, name, role, body_md, content_hash, created_at, updated_at)
		VALUES ('acc1', 'sk_old', 'legacy-skill', 'Legacy', 'discovery', '# playbook', 'hash1', 't0', 't0');

		CREATE TABLE skill_recordings (
			account_id TEXT NOT NULL,
			id TEXT NOT NULL,
			skill_id TEXT,
			submitted_by TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'queued',
			created_at TEXT NOT NULL,
			PRIMARY KEY (account_id, id)
		);
		INSERT INTO skill_recordings (account_id, id, skill_id, submitted_by, payload_json, created_at)
		VALUES ('acc1', 'rec1', 'sk_old', 'usr_bot', '# recorded', 't0');

		CREATE TABLE mcps (
			account_id TEXT NOT NULL,
			id TEXT NOT NULL,
			slug TEXT NOT NULL,
			name TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (account_id, id)
		);
		INSERT INTO mcps (account_id, id, slug, name, content_hash, created_at, updated_at)
		VALUES ('acc1', 'mcp1', 'exa', 'Exa', 'abc', 't0', 't0');

		CREATE TABLE memory_items (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			pod TEXT NOT NULL,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			body TEXT NOT NULL,
			importance INTEGER NOT NULL DEFAULT 2,
			pinned INTEGER NOT NULL DEFAULT 0,
			content_hash TEXT NOT NULL,
			created_by TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			recording_id TEXT
		);
		INSERT INTO memory_items (id, account_id, pod, kind, title, body, content_hash, created_by, created_at, updated_at, recording_id)
		VALUES ('mem1', 'acc1', 'common', 'fact', 'Portal quirk', 'Greenhouse times out', 'h1', 'usr_1', 't0', 't0', 'rec1');

		CREATE TABLE presence (
			user_id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			status TEXT,
			task_id TEXT,
			last_heartbeat TEXT NOT NULL,
			connected_at TEXT NOT NULL,
			user_agent TEXT
		);
		INSERT INTO presence (user_id, account_id, status, last_heartbeat, connected_at)
		VALUES ('usr_1', 'acc1', 'idle', 't0', 't0');

		CREATE TABLE a2a_peers (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			name TEXT,
			card_url TEXT NOT NULL UNIQUE,
			agent_url TEXT,
			created_at TEXT NOT NULL
		);
		INSERT INTO a2a_peers (id, account_id, name, card_url, created_at)
		VALUES ('peer1', 'acc1', 'Peer', 'https://peer.example/card', 't0');

		CREATE TABLE a2a_tasks (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			context_id TEXT NOT NULL,
			state TEXT NOT NULL,
			request_json TEXT,
			result_json TEXT,
			created_at TEXT NOT NULL
		);
		INSERT INTO a2a_tasks (id, account_id, context_id, state, request_json, result_json, created_at)
		VALUES
			('task1', 'acc1', 'ctx1', 'submitted', '{"kind":"old"}', NULL, 't0'),
			('task_done', 'acc1', 'ctx2', 'completed', '{"q":1}', '{"done":true,"artifact":"notes"}', 't0'),
			('task_result', 'acc1', 'ctx3', 'completed', NULL, '{"done":true}', 't0');

		CREATE TABLE jobs (
			account_id TEXT NOT NULL,
			id TEXT NOT NULL,
			company TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			apply_url TEXT,
			stopped INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (account_id, id)
		);
		CREATE INDEX idx_jobs_status ON jobs (account_id, status);
		INSERT INTO jobs (account_id, id, company, title, status, created_at, updated_at)
		VALUES ('acc1', 'job1', 'Acme', 'Engineer', 'shortlisted', 't0', 't0');

		CREATE TABLE token_burn (
			id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			account_id TEXT NOT NULL,
			ts TEXT NOT NULL,
			tool_name TEXT NOT NULL,
			duration_ms DOUBLE PRECISION,
			extra_json TEXT
		);
		INSERT INTO token_burn (account_id, ts, tool_name, duration_ms, extra_json)
		VALUES ('acc1', 't0', 'search', 12, '{}');

		CREATE TABLE secrets_meta (
			key TEXT PRIMARY KEY,
			value_hash TEXT NOT NULL,
			created_at TEXT NOT NULL,
			used_at TEXT,
			extra_json TEXT
		);
		INSERT INTO secrets_meta (key, value_hash, created_at, used_at)
		VALUES ('bootstrap', 'hashed', 't0', 't1');

		CREATE TABLE hub_blobs (
			account_id TEXT NOT NULL,
			key TEXT NOT NULL,
			content BYTEA NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (account_id, key)
		);
		INSERT INTO hub_blobs (account_id, key, content, updated_at)
		VALUES ('acc1', 'candidate.yaml', 'name: Ada'::bytea, 't0');

		CREATE TABLE message_reads (
			message_id TEXT NOT NULL,
			reader_key TEXT NOT NULL,
			read_at TEXT NOT NULL,
			PRIMARY KEY (message_id, reader_key)
		);
		CREATE TABLE mcp_oauth_clients (client_id TEXT PRIMARY KEY, client_name TEXT NOT NULL);
		CREATE TABLE mcp_auth_codes (code_hash TEXT PRIMARY KEY);
		CREATE TABLE mcp_grants (id TEXT PRIMARY KEY);
		CREATE TABLE mcp_spent_refreshes (grant_id TEXT NOT NULL, refresh_hash TEXT NOT NULL, PRIMARY KEY (grant_id, refresh_hash));
		CREATE TABLE agent_sessions (id TEXT PRIMARY KEY);
		CREATE TABLE agent_loops (id TEXT PRIMARY KEY, goal TEXT NOT NULL);
		INSERT INTO agent_loops (id, goal) VALUES ('loop1', 'find jobs');
		CREATE TABLE agent_uses (id TEXT PRIMARY KEY);
		CREATE TABLE agent_steers (id TEXT PRIMARY KEY);
	`)
	if err != nil {
		t.Fatalf("seed python leftovers: %v", err)
	}
}

func tableExists(t *testing.T, p *Postgres, ctx context.Context, table string) bool {
	t.Helper()
	var exists bool
	err := p.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = $1
	)`, table).Scan(&exists)
	if err != nil {
		t.Fatalf("table %s: %v", table, err)
	}
	return exists
}

func columnExists(t *testing.T, p *Postgres, ctx context.Context, table, column string) bool {
	t.Helper()
	var exists bool
	err := p.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2
	)`, table, column).Scan(&exists)
	if err != nil {
		t.Fatalf("column %s.%s: %v", table, column, err)
	}
	return exists
}

func assertNoColumn(t *testing.T, p *Postgres, ctx context.Context, table, column string) {
	t.Helper()
	if columnExists(t, p, ctx, table, column) {
		t.Fatalf("column %s.%s still exists", table, column)
	}
}
