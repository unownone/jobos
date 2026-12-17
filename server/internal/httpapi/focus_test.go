package httpapi

import (
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/store"
)

func TestFocusClock(t *testing.T) {
	start := time.Date(2026, 1, 1, 14, 30, 0, 0, time.UTC)
	ts := func(days int) string { return start.AddDate(0, 0, days).Format(time.RFC3339) }
	j := store.Job{Status: "applied"}
	events := []store.Event{{ToStatus: "applied", TS: ts(0)}, {ToStatus: "applied", TS: ts(7)}, {Action: "focus.note", TS: ts(8), Fields: mustJSON(activity{Kind: "note"})}}
	check := func(days int, expected string) {
		t.Helper()
		got := projectFocus(j, events, 10, 5, start.AddDate(0, 0, days))
		if got.Action != expected {
			t.Fatalf("day %d: %+v, want %s", days, got, expected)
		}
	}
	check(9, "")
	check(10, "Follow up")
	add := func(k string, d int) {
		events = append(events, store.Event{Action: "focus." + k, Fields: mustJSON(activity{Kind: k, At: ts(d)})})
	}
	add("sent", 11)
	check(15, "")
	check(16, "Follow up")
	add("draft", 16)
	check(16, "Review draft")
	add("reply", 17)
	check(17, "Reply")
	add("reviewed", 18)
	check(18, "")
	check(22, "Follow up")
	j.Stopped = true
	check(23, "")
	j.Stopped = false
	j.Status = "closed_expired"
	check(24, "")
}
func TestFocusEarlyReply(t *testing.T) {
	now := time.Now().UTC()
	events := []store.Event{{ToStatus: "applied", TS: now.Add(-time.Hour).Format(time.RFC3339)}, {Action: "focus.reply", Fields: mustJSON(activity{At: now.Format(time.RFC3339)})}}
	if got := projectFocus(store.Job{Status: "applied"}, events, 10, 5, now); got.Action != "Reply" {
		t.Fatal(got)
	}
}
