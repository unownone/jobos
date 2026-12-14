-- +goose Up
ALTER TABLE job_tag_definitions ADD COLUMN board JSONB;
ALTER TABLE people ADD COLUMN other_job_ids TEXT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE people DROP COLUMN other_job_ids;
ALTER TABLE job_tag_definitions DROP COLUMN board;
