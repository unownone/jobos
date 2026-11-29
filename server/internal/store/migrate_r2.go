package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed migrations/*.sql
var r2Migrations embed.FS

// migrateR2 applies the Round-2 owner migrations. hub migrate is the only caller.
func (p *Postgres) migrateR2(ctx context.Context) error {
	entries, err := fs.ReadDir(r2Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("r2 migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		raw, err := r2Migrations.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("r2 migration %s: %w", name, err)
		}
		if _, err := p.pool.Exec(ctx, string(raw)); err != nil {
			return fmt.Errorf("r2 migration %s: %w", name, err)
		}
	}
	return nil
}
