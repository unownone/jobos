package store

import (
	"context"
	"testing"
)

func TestJobTagsValidationFilteringAndSorting(t *testing.T) {
	ctx := context.Background()
	db := NewMemory()
	for _, d := range []TagDefinition{{Name: "salary", ValueType: "int"}, {Name: "remote", ValueType: "boolean"}, {Name: "note", ValueType: "string"}} {
		if err := db.SaveTagDefinition(ctx, "a", d); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveTagDefinition(ctx, "a", TagDefinition{Name: "salary", ValueType: "string"}); err != ErrConflict {
		t.Fatalf("type change: %v", err)
	}
	for _, id := range []string{"one", "two", "none", "empty"} {
		if err := db.SaveJob(ctx, Job{AccountID: "a", ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveJob(ctx, Job{AccountID: "b", ID: "one"}); err != nil {
		t.Fatal(err)
	}
	for id, value := range map[string]any{"one": float64(100), "two": float64(20), "empty": nil} {
		if err := db.SetJobTags(ctx, "a", id, []JobTag{{Name: "salary", ValueType: "int", Value: value}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetJobTags(ctx, "a", "one", []JobTag{{Name: "salary", ValueType: "int", Value: "100"}}); err == nil {
		t.Fatal("accepted wrong type")
	}
	if err := db.SetJobTags(ctx, "b", "one", []JobTag{{Name: "salary", ValueType: "int", Value: float64(2)}}); err == nil {
		t.Fatal("accepted another account's definition")
	}
	rows, n, _, err := db.ListJobs(ctx, JobFilter{AccountID: "a", Tag: "salary", SortTag: "salary", Dir: "asc", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || len(rows) != 2 || rows[0].ID != "two" || rows[1].ID != "one" {
		t.Fatalf("filter and numeric sort: %#v %d", rows, n)
	}
	rows, _, _, err = db.ListJobs(ctx, JobFilter{AccountID: "a", SortTag: "salary", Dir: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].ID != "one" || rows[1].ID != "two" {
		t.Fatalf("descending sort: %#v", rows)
	}
	if rows[2].ID != "none" && rows[2].ID != "empty" {
		t.Fatal("missing values not last")
	}
}

func TestPostgresJobTags(t *testing.T) {
	p := openIsolatedPostgres(t, postgresTestURL(t))
	ctx := context.Background()
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, d := range []TagDefinition{{Name: "salary", ValueType: "int"}, {Name: "remote", ValueType: "boolean"}} {
		if err := p.SaveTagDefinition(ctx, "a", d); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"one", "two", "none", "empty"} {
		if err := p.SaveJob(ctx, Job{AccountID: "a", ID: id, Company: id, Title: "Engineer", Status: "discovered", CreatedAt: "now", UpdatedAt: "now"}); err != nil {
			t.Fatal(err)
		}
	}
	for id, value := range map[string]any{"one": float64(100), "two": float64(20), "empty": nil} {
		if err := p.SetJobTags(ctx, "a", id, []JobTag{{Name: "salary", ValueType: "int", Value: value}}); err != nil {
			t.Fatal(err)
		}
	}
	rows, n, _, err := p.ListJobs(ctx, JobFilter{AccountID: "a", Tag: "salary", SortTag: "salary", Dir: "asc", View: "card", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || len(rows) != 2 || rows[0].ID != "two" || rows[1].ID != "one" || len(rows[0].Tags) != 1 {
		t.Fatalf("filter/sort/card: %#v count %d", rows, n)
	}
	job, err := p.Job(ctx, "a", "one")
	if err != nil || len(job.Tags) != 1 || job.Tags[0].Value != float64(100) {
		t.Fatalf("detail: %#v %v", job, err)
	}
	if err = p.SetJobTags(ctx, "a", "one", []JobTag{{Name: "salary", ValueType: "int", Value: float64(3)}, {Name: "remote", ValueType: "string", Value: "yes"}}); err == nil {
		t.Fatal("accepted wrong definition type")
	}
	job, err = p.Job(ctx, "a", "one")
	if err != nil || len(job.Tags) != 1 || job.Tags[0].Value != float64(100) {
		t.Fatalf("failed write must rollback: %#v %v", job, err)
	}
	rows, _, _, err = p.ListJobs(ctx, JobFilter{AccountID: "a", SortTag: "salary", Dir: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].ID != "one" || rows[1].ID != "two" {
		t.Fatalf("descending: %#v", rows)
	}
}

func TestDeleteKeepsSharedPerson(t *testing.T) {
	ctx := context.Background()
	db := NewMemory()
	for _, account := range []string{"a", "b"} {
		for _, id := range []string{"one", "two"} {
			if err := db.SaveJob(ctx, Job{AccountID: account, ID: id}); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.SavePerson(ctx, Person{AccountID: account, ID: "pat", JobID: "one", OtherJobIDs: []string{"two"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteJob(ctx, "a", "one"); err != nil {
		t.Fatal(err)
	}
	for account, want := range map[string]string{"a": "two", "b": "one"} {
		p, err := db.Person(ctx, account, "pat")
		if err != nil || p.JobID != want {
			t.Fatalf("%s: %+v %v", account, p, err)
		}
	}
}
