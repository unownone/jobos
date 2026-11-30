Numbered SQL migrations after the Go files `00001_baseline` and `00002_skill_usage` go in this directory.

Use goose headers:

```sql
-- +goose Up
-- +goose Down
```

Wrap `DO` blocks with `-- +goose StatementBegin` / `-- +goose StatementEnd`.
