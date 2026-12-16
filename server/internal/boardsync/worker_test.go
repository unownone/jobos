package boardsync

import (
	"context"
	"errors"
	"testing"

	"github.com/unownone/jobos/server/internal/store"
)

type testQueue struct {
	acked map[string]int64
	sent  []string
}

func (q *testQueue) PendingBoardSync(context.Context, int) ([]store.BoardSync, error) {
	return []store.BoardSync{
		{AccountID: "a", UID: "demo:alice", Revision: 8},
		{AccountID: "b", UID: "demo:bob", Revision: 9},
		{AccountID: "b", UID: "demo:unavailable", Revision: 9},
		{AccountID: "c", UID: "another:alice", Revision: 10},
	}, nil
}
func (q *testQueue) AckBoardSync(_ context.Context, account string, revision int64) error {
	q.acked[account] = revision
	return nil
}
func (q *testQueue) Publish(_ context.Context, uid string, _ int64) error {
	q.sent = append(q.sent, uid)
	if uid == "unavailable" {
		return errors.New("offline")
	}
	return nil
}
func TestFlushOnlyAcknowledgesCompleteAccounts(t *testing.T) {
	q := &testQueue{acked: map[string]int64{}}
	err := flush(context.Background(), q, "demo", q)
	if err == nil || len(q.acked) != 1 || q.acked["a"] != 8 || len(q.sent) != 3 {
		t.Fatalf("acknowledgements %v sends %v error %v", q.acked, q.sent, err)
	}
}
