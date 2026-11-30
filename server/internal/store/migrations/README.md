Numbered SQL migrations after `00002_skill_usage` (a Go migration) go in this directory.

Use goose headers:

```sql
-- +goose Up
-- +goose Down
```

Do not edit `00001_baseline` or `00002_skill_usage` in the parent package. Those are Go migrations.
