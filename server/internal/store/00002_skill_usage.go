package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(up00002SkillUsage, down00002SkillUsage)
}

func up00002SkillUsage(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range skillUsageUpSQL() {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("skill usage up: %w", err)
		}
	}
	return nil
}

func down00002SkillUsage(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range skillUsageDownSQL() {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("skill usage down: %w", err)
		}
	}
	return nil
}
