package httpapi

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/unownone/jobos/server/internal/store"
)

type alertTransport func(*http.Request) (*http.Response, error)

func (f alertTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAlertWindowsAndDelivery(t *testing.T) {
	ctx := context.Background()
	db := store.NewMemory()
	srv := Server{DB: db}
	at := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		id, account, status string
		offset              int
	}{
		{"past", "a", "expired", -1}, {"old", "a", "expired", -180}, {"now", "a", "apply_ready", 0},
		{"soon", "a", "shortlisted", 60}, {"edge", "a", "discovered", 180}, {"later", "a", "discovered", 181},
		{"submitted", "a", "applied", 15}, {"paused", "a", "apply_ready", 20}, {"other", "b", "discovered", 60}, {"closed", "a", "closed_expired", -10},
	} {
		j := store.Job{ID: row.id, AccountID: row.account, Status: row.status, Stopped: row.id == "paused", ExpirySource: "employer", ExpiresAt: at.Add(time.Duration(row.offset) * time.Minute).Format(time.RFC3339)}
		if err := db.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	d, err := srv.digest(ctx, "a", at)
	if err != nil || len(d.Expiring) != 2 || len(d.Expired) != 2 || d.Expiring[0].ID != "soon" || d.Expiring[1].ID != "edge" || d.Expired[0].ID != "past" || d.Expired[1].ID != "now" {
		t.Fatalf("%+v %v", d, err)
	}
	session := store.Session{ID: "device", AccountID: "a", LastSeen: at.Format(time.RFC3339), ExpiresAt: at.Add(24 * time.Hour).Format(time.RFC3339)}
	if err = db.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://fcm.googleapis.com/fcm/send/test"
	if err = db.SetAlert(ctx, session.ID, endpoint); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &http.Client{Transport: alertTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != endpoint || r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") || r.ContentLength != 0 {
			t.Fatal("unexpected push request")
		}
		code := 201
		if calls == 2 {
			code = 410
		}
		return &http.Response{StatusCode: code, Body: http.NoBody}, nil
	})}
	for _, delta := range []time.Duration{0, 0, 179 * time.Minute, 3 * time.Hour, 6 * time.Hour} {
		if err = srv.SendAlerts(ctx, at.Add(delta), client); err != nil {
			t.Fatal(err)
		}
		if delta < 3*time.Hour && calls != 1 {
			t.Fatal("duplicate or missing alert", calls)
		}
	}
	saved, _ := db.AlertEndpoint(ctx, session.ID)
	if calls != 2 || saved != "" {
		t.Fatal("expired push subscription retained", calls)
	}
}

func TestPushDestinationRestrictions(t *testing.T) {
	for _, bad := range []string{"http://fcm.googleapis.com/fcm/send/a", "https://localhost/fcm/send/a", "https://fcm.googleapis.com.evil.example/fcm/send/a", "https://fcm.googleapis.com:8080/fcm/send/a", "https://fcm.googleapis.com/fcm/send/%2e%2e/admin", "https://fcm.googleapis.com/other"} {
		if pushOrigin(bad) != "" {
			t.Fatal("accepted invalid endpoint", bad)
		}
	}
}

func TestBrowserAlertOptIn(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	signup := postJSON(t, client, ts.URL+"/api/auth/signup", `{"username":"alertuser","password":"long-enough"}`, "")
	csrf := signup.Header.Get("X-CSRF")
	signup.Body.Close()
	res := putBody(t, client, ts.URL+"/api/candidate", "text/yaml", readyCandidateYAML, csrf)
	res.Body.Close()
	check := func(method, path, body, token string, code int, want string) {
		t.Helper()
		r := send(t, client, method, ts.URL+"/api/"+path, "application/json", body, token)
		text := readBody(r)
		if r.StatusCode != code || !strings.Contains(text, want) || strings.Contains(text, "/fcm/send/") {
			t.Fatalf("%s %s %d %s", method, path, r.StatusCode, text)
		}
	}
	const endpoint = `{"endpoint":"https://fcm.googleapis.com/fcm/send/test"}`
	check("GET", "expiry-alerts", "", "", 200, "public_key")
	check("PUT", "expiry-alerts", endpoint, "", 403, "")
	check("PUT", "expiry-alerts", `{"endpoint":"https://example.com"}`, csrf, 422, "")
	check("PUT", "expiry-alerts", endpoint, csrf, 200, "true")
	check("GET", "expiry-digest?push=1", "", "", 200, "expired")
	check("DELETE", "expiry-alerts", "", csrf, 200, "false")
	check("GET", "expiry-digest?push=1", "", "", 403, "")
}
