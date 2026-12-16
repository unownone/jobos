// Package boardsync publishes account-scoped invalidations, never job contents.
package boardsync

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/unownone/jobos/server/internal/store"
)

type queue interface {
	PendingBoardSync(context.Context, int) ([]store.BoardSync, error)
	AckBoardSync(context.Context, string, int64) error
}
type sender interface {
	Publish(context.Context, string, int64) error
}

// Run retries failed deliveries after the database lease expires. Firestore's
// maximum transform makes duplicate and out-of-order commits harmless.
func Run(ctx context.Context, q queue, project string, p sender) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := flush(ctx, q, project, p); err != nil && ctx.Err() == nil {
				slog.Warn("board sync delayed", "error", err)
			}
		}
	}
}

func flush(ctx context.Context, q queue, project string, p sender) error {
	rows, err := q.PendingBoardSync(ctx, 10)
	if err != nil {
		return err
	}
	// An account may have more than one linked admin. Only acknowledge after
	// every recipient succeeded.
	failed := map[string]bool{}
	revisions := map[string]int64{}
	for _, row := range rows {
		revisions[row.AccountID] = row.Revision
		uid, ok := strings.CutPrefix(row.UID, project+":")
		if !ok {
			err = errors.New("identity belongs to another Firebase project")
			failed[row.AccountID] = true
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		sendErr := p.Publish(sendCtx, uid, row.Revision)
		cancel()
		if sendErr != nil {
			failed[row.AccountID] = true
			err = sendErr
		}
	}
	for account, rev := range revisions {
		if !failed[account] {
			if ackErr := q.AckBoardSync(ctx, account, rev); ackErr != nil {
				err = ackErr
			}
		}
	}
	return err
}
