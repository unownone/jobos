package agentflow

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestIdentifyKeepsOneControllerPerGrant(t *testing.T) {
	f := New()
	first := f.Identify("grant", "worker alpha", "find", json.RawMessage(`{"x":1}`))
	f.Identify("grant", "worker beta", "apply", nil)
	f.TouchAgent("grant", "worker gamma", true)
	rows := f.Agents("grant")
	if len(rows) != 1 || rows[0].Name != "worker alpha" || rows[0].Track != "apply" {
		t.Fatalf("controller rows = %#v", rows)
	}
	if rows[0].LastWorkAt == "" || first.GrantID != "grant" {
		t.Fatalf("missing activity: %#v", rows[0])
	}
	if f.Shared("grant") {
		t.Fatal("grant must not be represented as shared named agents")
	}
}

func TestControllersSummarizeOneActiveGrantWithoutSecrets(t *testing.T) {
	f := New()
	g := Grant{ID: "grant1", AccountID: "acct", ClientName: "Desktop", Scope: "jobos", AccessHash: "access-secret", RefreshHash: "refresh-secret", RefreshExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339), LastUsedAt: now()}
	f.grants[g.ID] = g
	f.Identify(g.ID, "worker", "find", nil)
	session := f.NewSession(g)
	session.Track = "apply"
	session.Lanes = []string{"find", "apply"}
	session.Capabilities = Capabilities{Browser: true, Reported: true}
	f.UpdateSession(session)
	f.RecordUse(session.ID, "skill", "job-apply")
	f.StartLoop(session.ID, "apply")
	rows := f.Controllers("acct")
	if len(rows) != 1 {
		t.Fatalf("got %d rows", len(rows))
	}
	row := rows[0]
	if row["id"] != "grant1" || row["name"] != "worker" || row["client_name"] != "Desktop" || row["track"] != "apply" || row["session_id"] != session.ID {
		t.Fatalf("bad summary %#v", row)
	}
	if session.AgentName != "" {
		t.Fatalf("session inherited another session identity: %#v", session)
	}
	if len(row["uses"].([]Use)) != 1 || len(row["loops"].([]Loop)) != 1 {
		t.Fatalf("missing session activity %#v", row)
	}
	raw, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(raw), "access-secret") || strings.Contains(string(raw), "refresh-secret") {
		t.Fatal("secret leaked")
	}
	if len(f.Controllers("other")) != 0 || len(f.AccountUses("other")) != 0 {
		t.Fatal("cross-account controller history")
	}
	f.EndSession(g.AccountID, session.ID)
	replacement := f.NewSession(g)
	if replacement.ID == session.ID || len(f.Controllers("acct")) != 1 {
		t.Fatal("reconnect must preserve controller and replace session")
	}
	f.Revoke("acct", g.ID)
	if got := f.Controllers("acct"); len(got) != 0 {
		t.Fatalf("revoked grant visible: %#v", got)
	}
}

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
