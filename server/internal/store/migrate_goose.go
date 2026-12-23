package store

import (
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// SQL migrations after 00002 live here. Go migrations 00001 and 00002 register
// via init in this package; goose merges them with these files by version.
//
//go:embed migrations
var sqlMigrations embed.FS

func (p *Postgres) migrate(ctx context.Context) error {
	return p.withGoose(func(provider *goose.Provider) error {
		_, err := provider.Up(ctx)
		if err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		return nil
	})
}

// MigrateDown rolls back one goose version (hub migrate down 1).
func (p *Postgres) MigrateDown(ctx context.Context) error {
	return p.withGoose(func(provider *goose.Provider) error {
		if _, err := provider.Down(ctx); err != nil {
			return fmt.Errorf("migrate down: %w", err)
		}
		return nil
	})
}

// MigrateDownTo rolls back every version above version. version itself stays.
func (p *Postgres) MigrateDownTo(ctx context.Context, version int64) error {
	return p.withGoose(func(provider *goose.Provider) error {
		if _, err := provider.DownTo(ctx, version); err != nil {
			return fmt.Errorf("migrate down to %d: %w", version, err)
		}
		return nil
	})
}

// MigrateStatus writes the goose version table to w.
func (p *Postgres) MigrateStatus(ctx context.Context, w io.Writer) error {
	return p.withGoose(func(provider *goose.Provider) error {
		stats, err := provider.Status(ctx)
		if err != nil {
			return fmt.Errorf("migrate status: %w", err)
		}
		for _, st := range stats {
			if st.Source == nil {
				fmt.Fprintf(w, "%-5s\n", st.State)
				continue
			}
			fmt.Fprintf(w, "%-5s %5d %s\n", st.State, st.Source.Version, st.Source.Path)
		}
		return nil
	})
}

func (p *Postgres) withGoose(fn func(*goose.Provider) error) error {
	db := stdlib.OpenDBFromPool(p.pool)
	defer db.Close()
	fsys, err := fs.Sub(sqlMigrations, "migrations")
	if err != nil {
		return fmt.Errorf("migrations embed: %w", err)
	}
	// An advisory lock keeps overlapping deploys from migrating at the same time.
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("goose lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("goose: %w", err)
	}
	return fn(provider)
}
