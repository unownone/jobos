-- +goose Up
-- Usernames are unique case-insensitively. Stops if two accounts already
-- share a lower(username). Do not auto-merge those rows; resolve them first.
-- +goose StatementBegin
DO $migrate$
DECLARE
  dup TEXT;
BEGIN
  SELECT string_agg(username, ', ')
  INTO dup
  FROM (
    SELECT lower(username) AS username
    FROM accounts
    GROUP BY lower(username)
    HAVING count(*) > 1
  ) collisions;
  IF dup IS NOT NULL THEN
    RAISE EXCEPTION 'R2-04 username collisions (resolve before retrying hub migrate): %', dup;
  END IF;
END
$migrate$;
-- +goose StatementEnd

UPDATE accounts SET username = lower(username) WHERE username <> lower(username);

CREATE UNIQUE INDEX IF NOT EXISTS accounts_username_lower_uidx ON accounts (lower(username));

-- +goose Down
DROP INDEX IF EXISTS accounts_username_lower_uidx;
