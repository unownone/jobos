package agentflow

import (
	"testing"
	"time"
)

func TestIndependentSessionActivity(t *testing.T) {
	f := New()
	g := Grant{AccountID: "a", ID: "g", RefreshExpiresAt: "2099-01-01T00:00:00Z"}
	f.grants[g.ID] = g
	a, b := f.NewSession(g), f.NewSession(g)
	if _, err := f.Claim(a.ID, "lead", "", "find"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Claim(a.ID, "other", "", "find"); err == nil {
		t.Fatal("identity replaced")
	}
	f.Claim(b.ID, "helper", "lead", "apply")
	f.RecordRequest(a.ID, "list_jobs", "ok", true)
	f.RecordRequest(b.ID, "identify", "ok", false)
	live := f.LiveStatus("a")
	if live["connections"] != 2 || live["working"] != 1 {
		t.Fatal(live)
	}
	old := f.sessions[a.ID]
	old.LastSeen = time.Now().UTC().Add(-5 * time.Minute).Format(time.RFC3339)
	f.sessions[a.ID] = old
	live = f.LiveStatus("a")
	if live["connections"] != 1 || live["working"] != 0 {
		t.Fatal(live)
	}
	f.EndSession("a", b.ID)
	if f.LiveStatus("a")["connections"] != 0 {
		t.Fatal("ended session counted")
	}
}
