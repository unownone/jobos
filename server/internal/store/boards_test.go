package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestBoardPredicateBindsRules(t *testing.T) {
	active := false
	args := []any{"tenant"}
	name := "Team's 100%_list"
	rule := BoardRules{Q: "50%_remote", Tag: "priority", Status: "discovered", Stopped: &active}
	sql := boardPredicate(name, rule, &args)
	if !reflect.DeepEqual(args, []any{"tenant", name, "discovered", false, "priority", "50%_remote"}) ||
		strings.Contains(sql, name) || strings.Contains(sql, rule.Q) || !strings.HasPrefix(sql, "(") || !strings.Contains(sql, " OR (") || !strings.Contains(sql, "lower($6)") {
		t.Fatalf("unsafe or incomplete board predicate %s %v", sql, args)
	}
	args = []any{"tenant"}
	if q := boardPredicate(name, BoardRules{}, &args); strings.Contains(q, " OR ") || len(args) != 2 {
		t.Fatalf("manual board must require a pin: %s", q)
	}
}

func TestBoardMembershipScope(t *testing.T) {
	db := NewMemory()
	ctx := context.Background()
	active := false
	rules := BoardRules{Q: "50%_remote", Tag: "priority", Status: "discovered", Stopped: &active}
	for _, d := range []TagDefinition{{Name: "priority", ValueType: "string"}, {Name: "Open Source", ValueType: "boolean", Board: &rules}, {Name: "Empty", ValueType: "boolean", Board: &BoardRules{}}} {
		if err := db.SaveTagDefinition(ctx, "a", d); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"both", "manual", "wildcard", "paused", "untagged", "automatic"} {
		j := Job{ID: id, AccountID: "a", Status: "discovered", Title: "50%_REMOTE", Stopped: id == "paused"}
		if id == "wildcard" {
			j.Title = "500 remote"
		}
		if id == "manual" {
			j.Status = "offer"
		}
		if id != "untagged" {
			j.Tags = []JobTag{{Name: "priority", ValueType: "string"}}
		}
		if id == "manual" || id == "both" {
			j.Tags = append(j.Tags, JobTag{Name: "Open Source", ValueType: "boolean"})
		}
		if err := db.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveJob(ctx, Job{ID: "outside", AccountID: "b", Tags: []JobTag{{Name: "Open Source"}}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		board, status string
		want          int
	}{{"Open Source", "", 3}, {"Open Source", "discovered", 2}, {"Empty", "", 0}} {
		rows, matched, total, err := db.ListJobs(ctx, JobFilter{AccountID: "a", Board: tc.board, Status: tc.status})
		if err != nil || total != 6 || matched != tc.want || len(rows) != tc.want {
			t.Fatalf("%+v: %d %d %v", tc, matched, total, err)
		}
	}
	for _, filter := range []JobFilter{{AccountID: "b", Board: "Open Source"}, {AccountID: "a", Board: "priority"}, {AccountID: "a", Board: "open source"}} {
		if _, _, _, err := db.ListJobs(ctx, filter); !errors.Is(err, ErrBoardNotFound) {
			t.Fatalf("%+v: %v", filter, err)
		}
	}
}
