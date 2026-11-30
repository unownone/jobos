-- +goose Up
-- Python Hub leftovers. The Go API never reads these tables or columns.
-- 00001 already copied body_md, payload_json, and submitted_by into the
-- columns Go selects. This migration copies anything that copy missed,
-- then drops the old objects.
--
-- hub_blobs is kept on purpose. Candidate YAML and resume bytes uploaded
-- before the blob driver may still live only in that table.
--
-- The serving Go revision does not reference the dropped objects, so this
-- stays compatible with that revision. Down recreates empty shapes; it does
-- not restore dropped rows.

-- A used Python bootstrap token lives in secrets_meta, not hub_kv.
-- +goose StatementBegin
DO $migrate$
BEGIN
  IF to_regclass(current_schema() || '.secrets_meta') IS NOT NULL
     AND to_regclass(current_schema() || '.hub_kv') IS NOT NULL THEN
    INSERT INTO hub_kv (key, value, updated_at)
    SELECT 'bootstrap.used', '1', coalesce(nullif(used_at, ''), created_at, '')
    FROM secrets_meta
    WHERE key = 'bootstrap'
      AND used_at IS NOT NULL
      AND used_at <> ''
    ON CONFLICT (key) DO NOTHING;
  END IF;
END
$migrate$;
-- +goose StatementEnd

-- Skills: keep body, drop the Python markdown column and unread catalog fields.
-- +goose StatementBegin
DO $migrate$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'skills' AND column_name = 'body_md'
  ) AND EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'skills' AND column_name = 'body'
  ) THEN
    UPDATE skills
    SET body = body_md
    WHERE (body IS NULL OR btrim(body) = '')
      AND body_md IS NOT NULL
      AND btrim(body_md) <> '';
  END IF;
END
$migrate$;
-- +goose StatementEnd

ALTER TABLE skills
  DROP COLUMN IF EXISTS body_md,
  DROP COLUMN IF EXISTS match_json,
  DROP COLUMN IF EXISTS inputs_json,
  DROP COLUMN IF EXISTS outputs_json,
  DROP COLUMN IF EXISTS origin_ref,
  DROP COLUMN IF EXISTS parent_skill_id,
  DROP COLUMN IF EXISTS content_hash,
  DROP COLUMN IF EXISTS reproducible,
  DROP COLUMN IF EXISTS proctor_status,
  DROP COLUMN IF EXISTS proctor_note,
  DROP COLUMN IF EXISTS proctor_evidence_json,
  DROP COLUMN IF EXISTS approved_at,
  DROP COLUMN IF EXISTS approved_by,
  DROP COLUMN IF EXISTS created_by;

-- Recordings: Go reads body and submitter_user_id.
-- +goose StatementBegin
DO $migrate$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'skill_recordings' AND column_name = 'payload_json'
  ) AND EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'skill_recordings' AND column_name = 'body'
  ) THEN
    UPDATE skill_recordings
    SET body = payload_json
    WHERE (body IS NULL OR btrim(body) = '')
      AND payload_json IS NOT NULL
      AND btrim(payload_json) <> '';
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'skill_recordings' AND column_name = 'submitted_by'
  ) AND EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'skill_recordings' AND column_name = 'submitter_user_id'
  ) THEN
    UPDATE skill_recordings
    SET submitter_user_id = submitted_by
    WHERE (submitter_user_id IS NULL OR btrim(submitter_user_id) = '')
      AND submitted_by IS NOT NULL
      AND btrim(submitted_by) <> '';
  END IF;
END
$migrate$;
-- +goose StatementEnd

ALTER TABLE skill_recordings
  DROP COLUMN IF EXISTS payload_json,
  DROP COLUMN IF EXISTS submitted_by,
  DROP COLUMN IF EXISTS queue_item_id,
  DROP COLUMN IF EXISTS proctor_evidence_json,
  DROP COLUMN IF EXISTS reviewed_by,
  DROP COLUMN IF EXISTS reviewed_at;

ALTER TABLE mcps
  DROP COLUMN IF EXISTS verdict,
  DROP COLUMN IF EXISTS reason,
  DROP COLUMN IF EXISTS next_action,
  DROP COLUMN IF EXISTS config_json,
  DROP COLUMN IF EXISTS hosted,
  DROP COLUMN IF EXISTS origin_ref,
  DROP COLUMN IF EXISTS version,
  DROP COLUMN IF EXISTS content_hash;

ALTER TABLE accounts DROP COLUMN IF EXISTS tracks_json;

ALTER TABLE token_burn
  DROP COLUMN IF EXISTS duration_ms,
  DROP COLUMN IF EXISTS extra_json;

-- memory_items.content_hash is still the dedupe key. These are not.
ALTER TABLE memory_items
  DROP COLUMN IF EXISTS created_track,
  DROP COLUMN IF EXISTS last_recalled_at,
  DROP COLUMN IF EXISTS recall_count,
  DROP COLUMN IF EXISTS recording_id;

-- connected_at was NOT NULL and is not in the Go INSERT, so heartbeats failed.
ALTER TABLE presence
  DROP COLUMN IF EXISTS status_hint,
  DROP COLUMN IF EXISTS connected_at,
  DROP COLUMN IF EXISTS task_kind,
  DROP COLUMN IF EXISTS job_id,
  DROP COLUMN IF EXISTS producing,
  DROP COLUMN IF EXISTS producing_at;

-- Python primary key was user_id. Go upserts ON CONFLICT (account_id, user_id).
-- +goose StatementBegin
DO $migrate$
BEGIN
  IF to_regclass(current_schema() || '.presence') IS NOT NULL
     AND NOT EXISTS (
       SELECT 1
       FROM pg_constraint c
       JOIN pg_class t ON t.oid = c.conrelid
       JOIN pg_namespace n ON n.oid = t.relnamespace
       WHERE n.nspname = current_schema()
         AND t.relname = 'presence'
         AND c.contype IN ('p', 'u')
         AND (
           SELECT array_agg(a.attname::text ORDER BY k.ord)
           FROM unnest(c.conkey) WITH ORDINALITY AS k(attnum, ord)
           JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
         ) = ARRAY['account_id', 'user_id']::text[]
     )
     AND NOT EXISTS (
       SELECT 1 FROM pg_indexes
       WHERE schemaname = current_schema()
         AND tablename = 'presence'
         AND indexdef ILIKE '%(account_id, user_id)%'
     )
  THEN
    EXECUTE 'CREATE UNIQUE INDEX presence_account_user_uidx ON presence (account_id, user_id)';
  END IF;
END
$migrate$;
-- +goose StatementEnd

-- Peers: Python stored the card on card_url. Go reads url. 00005 only
-- copied a column named endpoint, which this schema never had.
-- +goose StatementBegin
DO $migrate$
BEGIN
  IF to_regclass(current_schema() || '.a2a_peers') IS NULL THEN
    RETURN;
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'a2a_peers' AND column_name = 'card_url'
  ) THEN
    UPDATE a2a_peers
    SET url = card_url
    WHERE (url IS NULL OR btrim(url) = '')
      AND card_url IS NOT NULL
      AND btrim(card_url) <> '';
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'a2a_peers' AND column_name = 'agent_url'
  ) THEN
    UPDATE a2a_peers
    SET url = agent_url
    WHERE (url IS NULL OR btrim(url) = '')
      AND agent_url IS NOT NULL
      AND btrim(agent_url) <> '';
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'a2a_peers' AND column_name = 'endpoint'
  ) THEN
    UPDATE a2a_peers
    SET url = endpoint
    WHERE (url IS NULL OR btrim(url) = '')
      AND endpoint IS NOT NULL
      AND btrim(endpoint) <> '';
  END IF;
END
$migrate$;
-- +goose StatementEnd

ALTER TABLE a2a_peers
  DROP COLUMN IF EXISTS card_url,
  DROP COLUMN IF EXISTS agent_url,
  DROP COLUMN IF EXISTS card_json,
  DROP COLUMN IF EXISTS last_ok_at,
  DROP COLUMN IF EXISTS endpoint;

-- Tasks: Python required context_id and stored the body in request_json.
-- Go inserts track and payload_json.
ALTER TABLE a2a_tasks ADD COLUMN IF NOT EXISTS track TEXT NOT NULL DEFAULT '';
ALTER TABLE a2a_tasks ADD COLUMN IF NOT EXISTS payload_json TEXT NOT NULL DEFAULT '{}';

-- A row can have both a request and a completed result. Copying the request
-- first used to hide the result, and the next statement then dropped it.
-- One field is copied as-is. Both are kept under request and result.
-- +goose StatementBegin
DO $migrate$
DECLARE
  rec RECORD;
  has_request BOOLEAN;
  has_result BOOLEAN;
  req JSONB;
  res JSONB;
BEGIN
  IF to_regclass(current_schema() || '.a2a_tasks') IS NULL THEN
    RETURN;
  END IF;
  SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'a2a_tasks' AND column_name = 'request_json'
  ) INTO has_request;
  SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'a2a_tasks' AND column_name = 'result_json'
  ) INTO has_result;
  IF NOT has_request AND NOT has_result THEN
    RETURN;
  END IF;
  IF has_request AND has_result THEN
    FOR rec IN
      SELECT id, request_json, result_json
      FROM a2a_tasks
      WHERE payload_json IS NULL OR btrim(payload_json) IN ('', '{}')
    LOOP
      req := NULL;
      res := NULL;
      IF rec.request_json IS NOT NULL AND btrim(rec.request_json) <> '' THEN
        BEGIN
          req := rec.request_json::jsonb;
        EXCEPTION WHEN others THEN
          req := to_jsonb(rec.request_json);
        END;
      END IF;
      IF rec.result_json IS NOT NULL AND btrim(rec.result_json) <> '' THEN
        BEGIN
          res := rec.result_json::jsonb;
        EXCEPTION WHEN others THEN
          res := to_jsonb(rec.result_json);
        END;
      END IF;
      IF req IS NOT NULL AND res IS NOT NULL THEN
        UPDATE a2a_tasks
        SET payload_json = jsonb_build_object('request', req, 'result', res)::text
        WHERE id = rec.id;
      ELSIF req IS NOT NULL THEN
        UPDATE a2a_tasks SET payload_json = rec.request_json WHERE id = rec.id;
      ELSIF res IS NOT NULL THEN
        UPDATE a2a_tasks SET payload_json = rec.result_json WHERE id = rec.id;
      END IF;
    END LOOP;
  ELSIF has_request THEN
    UPDATE a2a_tasks
    SET payload_json = request_json
    WHERE (payload_json IS NULL OR btrim(payload_json) IN ('', '{}'))
      AND request_json IS NOT NULL
      AND btrim(request_json) <> '';
  ELSE
    UPDATE a2a_tasks
    SET payload_json = result_json
    WHERE (payload_json IS NULL OR btrim(payload_json) IN ('', '{}'))
      AND result_json IS NOT NULL
      AND btrim(result_json) <> '';
  END IF;
END
$migrate$;
-- +goose StatementEnd

ALTER TABLE a2a_tasks
  DROP COLUMN IF EXISTS context_id,
  DROP COLUMN IF EXISTS skill_id,
  DROP COLUMN IF EXISTS from_user_id,
  DROP COLUMN IF EXISTS message_id,
  DROP COLUMN IF EXISTS request_json,
  DROP COLUMN IF EXISTS result_json,
  DROP COLUMN IF EXISTS updated_at;

-- Same keys as the indexes 00001 and 00006 create.
DROP INDEX IF EXISTS idx_jobs_status;
DROP INDEX IF EXISTS idx_jobs_apply_url;
DROP INDEX IF EXISTS idx_jobs_account;

-- Replaced by oauth_* and by in-memory loop state. mcp_auth_codes and
-- mcp_spent_refreshes were short-lived. agent_* rows are not loaded.
DROP TABLE IF EXISTS agent_steers;
DROP TABLE IF EXISTS agent_uses;
DROP TABLE IF EXISTS agent_loops;
DROP TABLE IF EXISTS agent_sessions;
DROP TABLE IF EXISTS mcp_spent_refreshes;
DROP TABLE IF EXISTS mcp_auth_codes;
DROP TABLE IF EXISTS mcp_grants;
DROP TABLE IF EXISTS mcp_oauth_clients;
DROP TABLE IF EXISTS message_reads;
DROP TABLE IF EXISTS secrets_meta;

-- +goose Down
-- Empty stand-ins so this version can roll back. Row contents are gone.

CREATE TABLE IF NOT EXISTS secrets_meta (
    key TEXT PRIMARY KEY,
    value_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    used_at TEXT,
    extra_json TEXT
);

CREATE TABLE IF NOT EXISTS message_reads (
    message_id TEXT NOT NULL,
    reader_key TEXT NOT NULL,
    read_at TEXT NOT NULL,
    PRIMARY KEY (message_id, reader_key)
);

CREATE TABLE IF NOT EXISTS mcp_oauth_clients (
    client_id TEXT PRIMARY KEY,
    client_name TEXT NOT NULL,
    redirect_uris_json TEXT NOT NULL,
    auth_method TEXT NOT NULL,
    secret_hash TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS mcp_auth_codes (
    code_hash TEXT PRIMARY KEY,
    client_id TEXT NOT NULL,
    account_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    code_challenge TEXT NOT NULL,
    scope TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS mcp_grants (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    client_name TEXT NOT NULL,
    access_hash TEXT NOT NULL,
    refresh_hash TEXT NOT NULL,
    previous_refresh_hash TEXT,
    access_expires_at TEXT NOT NULL,
    refresh_expires_at TEXT NOT NULL,
    scope TEXT NOT NULL,
    session_id TEXT,
    created_at TEXT NOT NULL,
    last_used_at TEXT,
    revoked_at TEXT
);

CREATE TABLE IF NOT EXISTS mcp_spent_refreshes (
    grant_id TEXT NOT NULL,
    refresh_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (grant_id, refresh_hash)
);

CREATE TABLE IF NOT EXISTS agent_sessions (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    grant_id TEXT NOT NULL,
    label TEXT NOT NULL,
    lanes_json TEXT NOT NULL DEFAULT '[]',
    capabilities_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_loops (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    lane TEXT NOT NULL,
    goal TEXT NOT NULL,
    status TEXT NOT NULL,
    step INTEGER NOT NULL DEFAULT 0,
    cursor_json TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_uses (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    slug TEXT NOT NULL,
    note TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_steers (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    session_id TEXT,
    author_user_id TEXT NOT NULL,
    body TEXT NOT NULL,
    created_at TEXT NOT NULL
);

ALTER TABLE skills
  ADD COLUMN IF NOT EXISTS body_md TEXT,
  ADD COLUMN IF NOT EXISTS match_json TEXT,
  ADD COLUMN IF NOT EXISTS inputs_json TEXT,
  ADD COLUMN IF NOT EXISTS outputs_json TEXT,
  ADD COLUMN IF NOT EXISTS origin_ref TEXT,
  ADD COLUMN IF NOT EXISTS parent_skill_id TEXT,
  ADD COLUMN IF NOT EXISTS content_hash TEXT,
  ADD COLUMN IF NOT EXISTS reproducible BOOLEAN,
  ADD COLUMN IF NOT EXISTS proctor_status TEXT,
  ADD COLUMN IF NOT EXISTS proctor_note TEXT,
  ADD COLUMN IF NOT EXISTS proctor_evidence_json TEXT,
  ADD COLUMN IF NOT EXISTS approved_at TEXT,
  ADD COLUMN IF NOT EXISTS approved_by TEXT,
  ADD COLUMN IF NOT EXISTS created_by TEXT;

ALTER TABLE skill_recordings
  ADD COLUMN IF NOT EXISTS payload_json TEXT,
  ADD COLUMN IF NOT EXISTS submitted_by TEXT,
  ADD COLUMN IF NOT EXISTS queue_item_id TEXT,
  ADD COLUMN IF NOT EXISTS proctor_evidence_json TEXT,
  ADD COLUMN IF NOT EXISTS reviewed_by TEXT,
  ADD COLUMN IF NOT EXISTS reviewed_at TEXT;

ALTER TABLE mcps
  ADD COLUMN IF NOT EXISTS verdict TEXT,
  ADD COLUMN IF NOT EXISTS reason TEXT,
  ADD COLUMN IF NOT EXISTS next_action TEXT,
  ADD COLUMN IF NOT EXISTS config_json TEXT,
  ADD COLUMN IF NOT EXISTS hosted TEXT,
  ADD COLUMN IF NOT EXISTS origin_ref TEXT,
  ADD COLUMN IF NOT EXISTS version INTEGER,
  ADD COLUMN IF NOT EXISTS content_hash TEXT;

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS tracks_json TEXT;
ALTER TABLE token_burn
  ADD COLUMN IF NOT EXISTS duration_ms DOUBLE PRECISION,
  ADD COLUMN IF NOT EXISTS extra_json TEXT;
ALTER TABLE memory_items
  ADD COLUMN IF NOT EXISTS created_track TEXT,
  ADD COLUMN IF NOT EXISTS last_recalled_at TEXT,
  ADD COLUMN IF NOT EXISTS recall_count INTEGER,
  ADD COLUMN IF NOT EXISTS recording_id TEXT;
ALTER TABLE presence
  ADD COLUMN IF NOT EXISTS status_hint TEXT,
  ADD COLUMN IF NOT EXISTS connected_at TEXT,
  ADD COLUMN IF NOT EXISTS task_kind TEXT,
  ADD COLUMN IF NOT EXISTS job_id TEXT,
  ADD COLUMN IF NOT EXISTS producing BOOLEAN,
  ADD COLUMN IF NOT EXISTS producing_at TEXT;
ALTER TABLE a2a_peers
  ADD COLUMN IF NOT EXISTS card_url TEXT,
  ADD COLUMN IF NOT EXISTS agent_url TEXT,
  ADD COLUMN IF NOT EXISTS card_json TEXT,
  ADD COLUMN IF NOT EXISTS last_ok_at TEXT,
  ADD COLUMN IF NOT EXISTS endpoint TEXT;
ALTER TABLE a2a_tasks
  ADD COLUMN IF NOT EXISTS context_id TEXT,
  ADD COLUMN IF NOT EXISTS skill_id TEXT,
  ADD COLUMN IF NOT EXISTS from_user_id TEXT,
  ADD COLUMN IF NOT EXISTS message_id TEXT,
  ADD COLUMN IF NOT EXISTS request_json TEXT,
  ADD COLUMN IF NOT EXISTS result_json TEXT,
  ADD COLUMN IF NOT EXISTS updated_at TEXT;

DROP INDEX IF EXISTS presence_account_user_uidx;

CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs (account_id, status);
CREATE INDEX IF NOT EXISTS idx_jobs_apply_url ON jobs (account_id, apply_url);
CREATE INDEX IF NOT EXISTS idx_jobs_account ON jobs (account_id, updated_at);
