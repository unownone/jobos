-- +goose Up
CREATE TABLE execution_receipts (
 account_id TEXT NOT NULL, approval TEXT NOT NULL, job_id TEXT NOT NULL,
 worker TEXT NOT NULL, issued TEXT NOT NULL, PRIMARY KEY(account_id, approval)
);
-- +goose Down
DROP TABLE execution_receipts;
