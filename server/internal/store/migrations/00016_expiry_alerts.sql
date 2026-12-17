-- +goose Up
CREATE TABLE web_push_key (singleton BOOLEAN PRIMARY KEY CHECK (singleton), private_key BYTEA NOT NULL);
CREATE TABLE expiry_alerts (
 session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
 endpoint TEXT NOT NULL UNIQUE,
 next_check TEXT NOT NULL DEFAULT ''
);
CREATE INDEX expiry_alerts_due ON expiry_alerts(next_check);
CREATE INDEX listing_digest ON jobs(account_id, expires_at) WHERE NOT stopped;
-- +goose Down
DROP INDEX listing_digest;
DROP TABLE expiry_alerts;
DROP TABLE web_push_key;
