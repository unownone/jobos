-- +goose Up
-- Card list is always LIMIT 10 ordered by updated_at; status and apply_url
-- filters skip a sequential scan. CREATE TABLE in 00001 already has these
-- on a fresh database. IF NOT EXISTS keeps this a no-op there.
CREATE INDEX IF NOT EXISTS jobs_account_updated_idx ON jobs (account_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS jobs_account_status_idx ON jobs (account_id, status);
CREATE INDEX IF NOT EXISTS jobs_account_apply_url_idx ON jobs (account_id, apply_url) WHERE apply_url <> '';

-- +goose Down
DROP INDEX IF EXISTS jobs_account_apply_url_idx;
DROP INDEX IF EXISTS jobs_account_status_idx;
DROP INDEX IF EXISTS jobs_account_updated_idx;
