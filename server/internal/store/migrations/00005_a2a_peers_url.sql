-- +goose Up
-- Older a2a_peers tables were created without url. Add it and copy a legacy
-- endpoint column when that name is what production still has.
-- Fresh databases already have url/name/created_at from 00001 schemaSQL.
ALTER TABLE a2a_peers ADD COLUMN IF NOT EXISTS url TEXT NOT NULL DEFAULT '';
ALTER TABLE a2a_peers ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '';
ALTER TABLE a2a_peers ADD COLUMN IF NOT EXISTS created_at TEXT NOT NULL DEFAULT '';

-- +goose StatementBegin
DO $migrate$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'a2a_peers'
      AND column_name = 'endpoint'
  ) THEN
    UPDATE a2a_peers SET url = endpoint WHERE url = '' AND endpoint IS NOT NULL;
  END IF;
END
$migrate$;
-- +goose StatementEnd

-- +goose Down
-- Columns are also created by 00001 on a fresh database. Do not drop them.
