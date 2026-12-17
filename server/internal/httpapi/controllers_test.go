package httpapi

import (
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/store"
)

func TestWorkerIsolationAndExpiry(t *testing.T) {
	current := time.Now().UTC()
	event := func(id, session, state string, age time.Duration) store.Event {
		return store.Event{Fields: mustJSON(controllerEntry{Action: "report_worker", Worker: id, Session: session, Outcome: state, At: current.Add(-age).Format(time.RFC3339)})}
	}
	workers, audit := controllerHistory([]store.Event{
		event("one", "s", "completed", 0), event("one", "s", "running", time.Minute),
		event("two", "other", "running", time.Minute), event("three", "s", "running", time.Hour),
		event("four", "s", "blocked", time.Minute),
	}, "s", current)
	if len(audit) != 5 || len(workers) != 1 || workers[0]["id"] != "four" {
		t.Fatal(workers, audit)
	}
}
