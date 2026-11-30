-- +goose Up
-- A tenant fork keeps the starter slug. Uniqueness is per account and owner,
-- not one slug for the whole Hub.
DROP INDEX IF EXISTS skills_slug_lower_uidx;

DELETE FROM skills
WHERE slug <> ''
  AND id IN (
    SELECT id FROM (
      SELECT id,
             row_number() OVER (
               PARTITION BY account_id, coalesce(owner_user_id, ''), lower(slug)
               ORDER BY
                 CASE WHEN scope = 'shared' THEN 0 ELSE 1 END,
                 length(coalesce(body, '')) DESC,
                 id
             ) AS rn
      FROM skills
      WHERE slug <> ''
    ) ranked
    WHERE rn > 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS skills_account_owner_slug_uidx
  ON skills (account_id, coalesce(owner_user_id, ''), lower(slug))
  WHERE slug <> '';

-- +goose Down
DROP INDEX IF EXISTS skills_account_owner_slug_uidx;
CREATE UNIQUE INDEX IF NOT EXISTS skills_slug_lower_uidx ON skills (lower(slug)) WHERE slug <> '';
