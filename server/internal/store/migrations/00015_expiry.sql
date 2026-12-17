-- +goose Up
ALTER TABLE jobs ADD COLUMN expires_at TEXT NOT NULL DEFAULT '', ADD COLUMN expiry_source TEXT NOT NULL DEFAULT '';
CREATE INDEX jobs_expiry ON jobs(expires_at) WHERE status IN ('discovered','enriching','shortlisted','apply_ready','applying','apply_blocked');
-- +goose Down
DROP INDEX jobs_expiry;
ALTER TABLE jobs DROP COLUMN expires_at, DROP COLUMN expiry_source;
