-- +goose Up
-- A definition belongs to an account and fixes the type for every value.
CREATE TABLE job_tag_definitions (
    account_id TEXT NOT NULL,
    name TEXT NOT NULL CHECK (name <> '' AND name = btrim(name)),
    value_type TEXT NOT NULL CHECK (value_type IN ('int', 'string', 'boolean')),
    PRIMARY KEY (account_id, name),
    UNIQUE (account_id, name, value_type)
);

CREATE TABLE job_tags (
    account_id TEXT NOT NULL,
    job_id TEXT NOT NULL,
    name TEXT NOT NULL,
    value_type TEXT NOT NULL,
    int_value BIGINT,
    string_value TEXT,
    boolean_value BOOLEAN,
    PRIMARY KEY (account_id, job_id, name),
    FOREIGN KEY (account_id, job_id) REFERENCES jobs (account_id, id) ON DELETE CASCADE,
    FOREIGN KEY (account_id, name, value_type) REFERENCES job_tag_definitions (account_id, name, value_type),
    CHECK (
        (value_type = 'int' AND string_value IS NULL AND boolean_value IS NULL) OR
        (value_type = 'string' AND int_value IS NULL AND boolean_value IS NULL) OR
        (value_type = 'boolean' AND int_value IS NULL AND string_value IS NULL)
    )
);
CREATE INDEX job_tags_lookup_idx ON job_tags (account_id, name, job_id);

-- +goose Down
DROP TABLE job_tags;
DROP TABLE job_tag_definitions;
