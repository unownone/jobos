-- [MIGRATION-OWNER] R2-05
-- One skill row per slug. Prefer scope=shared, then the longest body.
-- This deletes the losing duplicate rows. Review the preview query in the
-- pull request before running hub migrate on production.
DELETE FROM skills
WHERE slug <> ''
  AND id IN (
    SELECT id FROM (
      SELECT id,
             row_number() OVER (
               PARTITION BY lower(slug)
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

CREATE UNIQUE INDEX IF NOT EXISTS skills_slug_lower_uidx ON skills (lower(slug)) WHERE slug <> '';
