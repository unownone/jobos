-- +goose Up
-- One transactional workspace snapshot. Empty means no runs or boards.
CREATE TABLE workflow_state (
 account_id TEXT PRIMARY KEY,
 snapshot JSONB NOT NULL DEFAULT '{}'
);
-- +goose Down
DROP TABLE workflow_state;
