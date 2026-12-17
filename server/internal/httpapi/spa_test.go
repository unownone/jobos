package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
)

func TestSPAServesIndexAndLeavesAPI(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("find-jobs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("spa-js"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := New(config.Config{WebRoot: dir}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	page := getBody(t, ts.URL+"/login")
	if !strings.Contains(page, "find-jobs") {
		t.Fatalf("login page %s", page)
	}
	asset := getBody(t, ts.URL+"/assets/app.js")
	if asset != "spa-js" {
		t.Fatalf("asset %s", asset)
	}
	health := getBody(t, ts.URL+"/health")
	if !strings.Contains(health, `"ok":true`) {
		t.Fatalf("health %s", health)
	}
	res, err := http.Get(ts.URL + "/api/jobs")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(res)
	if res.StatusCode != 401 || strings.Contains(body, "find-jobs") {
		t.Fatalf("api %d %s", res.StatusCode, body)
	}
	file, ok := spaFile(dir, "/../../etc/passwd")
	if !ok || !strings.HasPrefix(file, dir) {
		t.Fatalf("escape %q %v", file, ok)
	}
}

func TestSplitOriginRedirectsKnownUIRoutesAnd404sUnknown(t *testing.T) {
	srv := New(config.Config{
		PublicURL:   "https://jobs.ikr.one",
		FrontendURL: "https://jobos.ikr.one",
	}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	hop := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, tc := range []struct {
		path     string
		wantLoc  string
		wantCode int
	}{
		{"/", "https://jobos.ikr.one/", http.StatusFound},
		{"/board?expiry=1", "https://jobos.ikr.one/board?expiry=1", http.StatusFound},
		{"/login?next=%2Foauth%2Fauthorize%3Fclient_id%3Dc1", "https://jobos.ikr.one/login?next=%2Foauth%2Fauthorize%3Fclient_id%3Dc1", http.StatusFound},
		{"/admin/skills", "https://jobos.ikr.one/admin/skills", http.StatusFound},
		{"/assets/app.js", "", http.StatusNotFound},
		{"/nonexistent-ui-route", "", http.StatusNotFound},
		{"/api/nonexistent", "", http.StatusNotFound},
	} {
		res, err := hop.Get(ts.URL + tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		res.Body.Close()
		if res.StatusCode != tc.wantCode {
			t.Fatalf("%s: status=%d want=%d", tc.path, res.StatusCode, tc.wantCode)
		}
		if tc.wantLoc != "" && res.Header.Get("Location") != tc.wantLoc {
			t.Fatalf("%s: location=%q want=%q", tc.path, res.Header.Get("Location"), tc.wantLoc)
		}
	}
}

func getBody(t *testing.T, url string) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	return readBody(res)
}
