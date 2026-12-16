-- +goose Up
CREATE TABLE firebase_identities (
 uid TEXT PRIMARY KEY,
 user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
 email TEXT NOT NULL CHECK (email <> ''),
 verified_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX firebase_verified_email ON firebase_identities (lower(email));
-- +goose Down
DROP TABLE firebase_identities;
