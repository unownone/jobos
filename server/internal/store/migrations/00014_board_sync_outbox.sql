-- +goose Up
CREATE TABLE board_sync_outbox (
 account_id TEXT PRIMARY KEY,
 revision BIGINT NOT NULL DEFAULT 1,
 queued_at TIMESTAMPTZ DEFAULT now(),
 retry_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose StatementBegin
CREATE FUNCTION enqueue_board_sync(target_account TEXT) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS (SELECT 1 FROM users u JOIN firebase_identities f ON f.user_id=u.id WHERE u.account_id=target_account) THEN
  INSERT INTO board_sync_outbox(account_id,revision) VALUES(target_account,1)
  ON CONFLICT(account_id) DO UPDATE SET revision=board_sync_outbox.revision+1, queued_at=now();
 END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION board_sync_jobs_trigger() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM enqueue_board_sync(CASE WHEN TG_OP='DELETE' THEN OLD.account_id ELSE NEW.account_id END);
 IF TG_OP='UPDATE' AND OLD.account_id<>NEW.account_id THEN PERFORM enqueue_board_sync(OLD.account_id); END IF;
 RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER jobs_board_sync AFTER INSERT OR UPDATE OR DELETE ON jobs FOR EACH ROW EXECUTE FUNCTION board_sync_jobs_trigger();

-- +goose StatementBegin
CREATE FUNCTION board_sync_firebase_trigger() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target_account TEXT;
BEGIN
 SELECT account_id INTO target_account FROM users WHERE id=NEW.user_id;
 IF target_account IS NOT NULL THEN PERFORM enqueue_board_sync(target_account); END IF;
 RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER firebase_board_sync AFTER INSERT ON firebase_identities FOR EACH ROW EXECUTE FUNCTION board_sync_firebase_trigger();

CREATE INDEX board_sync_pending ON board_sync_outbox (retry_at, queued_at) WHERE queued_at IS NOT NULL;
INSERT INTO board_sync_outbox(account_id)
 SELECT DISTINCT u.account_id FROM users u JOIN firebase_identities f ON f.user_id=u.id
 ON CONFLICT DO NOTHING;

-- +goose Down
DROP TRIGGER IF EXISTS firebase_board_sync ON firebase_identities;
DROP TRIGGER IF EXISTS jobs_board_sync ON jobs;
DROP FUNCTION IF EXISTS board_sync_firebase_trigger();
DROP FUNCTION IF EXISTS board_sync_jobs_trigger();
DROP FUNCTION IF EXISTS enqueue_board_sync(TEXT);
DROP TABLE IF EXISTS board_sync_outbox;
