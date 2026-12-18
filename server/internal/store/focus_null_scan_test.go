package store

import "testing"

func TestScanJobCardToleratesNullColumns(t *testing.T) {
	row := stubRow{vals: []any{
		"acc_1", "job_1", "Acme", "Engineer", nil, nil, nil, nil,
		nil, nil, "shortlisted", nil, nil, nil, nil, nil,
		nil, nil, false, nil, "2026-01-01T00:00:00Z", []byte("[]"),
	}}
	j, err := scanJobCard(row)
	if err != nil {
		t.Fatalf("scanJobCard failed on NULL columns: %v", err)
	}
	if j.ID != "job_1" || j.Remote != "" || string(j.Rejection) != "" {
		t.Fatalf("unexpected job: %+v", j)
	}
}

func TestScanJobToleratesNullColumns(t *testing.T) {
	row := stubRow{vals: []any{
		"acc_1", "job_1", "Acme", "Engineer", nil, nil, nil, nil, nil, nil, nil,
		nil, "shortlisted", nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, false, nil,
		nil, "2026-01-01T00:00:00Z", nil, []byte("[]"),
	}}
	j, err := scanJob(row)
	if err != nil {
		t.Fatalf("scanJob failed on NULL columns: %v", err)
	}
	if j.ID != "job_1" || j.Remote != "" {
		t.Fatalf("unexpected job: %+v", j)
	}
}

func TestScanEventToleratesNullColumns(t *testing.T) {
	row := stubRow{vals: []any{
		int64(42), "acc_1", "2026-01-01T00:00:00Z", nil, nil, nil, "create", nil, nil, nil, nil,
	}}
	e, err := scanEvent(row)
	if err != nil {
		t.Fatalf("scanEvent failed on NULL columns: %v", err)
	}
	if e.ID != 42 || e.Actor != "" || e.JobID != "" || string(e.Fields) != "" {
		t.Fatalf("unexpected event: %+v", e)
	}
}
