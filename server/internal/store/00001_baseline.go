package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(up00001Baseline, down00001Baseline)
}

func up00001Baseline(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return err
	}
	for _, stmt := range baselineRepairSQL() {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
	}
	return nil
}

func down00001Baseline(context.Context, *sql.Tx) error {
	return fmt.Errorf("baseline cannot be rolled back")
}
