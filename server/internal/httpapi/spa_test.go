package httpapi

import (
	"encoding/binary"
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

	missing, err := http.Get(ts.URL + "/this-should-404-xyz")
	if err != nil {
		t.Fatal(err)
	}
	missingBody := readBody(missing)
	if missing.StatusCode != http.StatusNotFound || !strings.Contains(missingBody, "find-jobs") {
		t.Fatalf("unknown path %d %s", missing.StatusCode, missingBody)
	}
	login, err := http.Get(ts.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	readBody(login)
	if login.StatusCode != http.StatusOK {
		t.Fatalf("login status %d", login.StatusCode)
	}
}

func TestSEORobotsAndSitemap(t *testing.T) {
	srv := New(config.Config{PublicURL: "https://ikr.one"}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	robots := getBody(t, ts.URL+"/robots.txt")
	if !strings.Contains(robots, "Disallow: /api/") || !strings.Contains(robots, "Disallow: /home") || !strings.Contains(robots, "Sitemap: https://ikr.one/sitemap.xml") {
		t.Fatalf("robots %s", robots)
	}
	res, err := http.Get(ts.URL + "/sitemap.xml")
	if err != nil {
		t.Fatal(err)
	}
	sitemap := readBody(res)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "xml") {
		t.Fatalf("sitemap %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if !strings.Contains(sitemap, "<loc>https://ikr.one/</loc>") || !strings.Contains(sitemap, "<loc>https://ikr.one/login</loc>") || !strings.Contains(sitemap, "<loc>https://ikr.one/signin</loc>") {
		t.Fatalf("sitemap %s", sitemap)
	}
	if strings.Contains(sitemap, "/home") || strings.Contains(sitemap, "/board") || strings.Contains(sitemap, "<html") {
		t.Fatalf("sitemap leaked private pages %s", sitemap)
	}

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/robots.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "jobs.ikr.one"
	hosted, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	hostedBody := readBody(hosted)
	if !strings.Contains(hostedBody, "Sitemap: https://jobs.ikr.one/sitemap.xml") {
		t.Fatalf("hosted robots %s", hostedBody)
	}
}

func TestLoggedOutHTMLMetaAndPrivateNoIndex(t *testing.T) {
	dir := t.TempDir()
	index := `<!doctype html><html><head>
<title>jobOS — job harness by Imon Kalyan Roy</title>
<meta name="robots" content="index, follow" />
<meta name="description" content="jobOS is a job harness by Imon Kalyan Roy." />
<link rel="canonical" href="https://jobs.ikr.one/" />
<meta property="og:image" content="https://jobs.ikr.one/og.png" />
</head><body><div id="root"><main><h1>jobOS</h1></main></div></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "og.png"), []byte("png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := New(config.Config{WebRoot: dir, PublicURL: "https://jobs.ikr.one"}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	login := getBody(t, ts.URL+"/login")
	root := getBody(t, ts.URL+"/")
	signin := getBody(t, ts.URL+"/signin")
	if login != root || signin != root {
		t.Fatalf("public html mismatch")
	}
	if !strings.Contains(login, `content="index, follow"`) || !strings.Contains(login, "<h1>jobOS</h1>") || !strings.Contains(login, "https://jobs.ikr.one/og.png") {
		t.Fatalf("login html %s", login)
	}
	home := getBody(t, ts.URL+"/home")
	if !strings.Contains(home, `content="noindex, nofollow"`) {
		t.Fatalf("home html %s", home)
	}
	missing, err := http.Get(ts.URL + "/missing-page")
	if err != nil {
		t.Fatal(err)
	}
	missingBody := readBody(missing)
	if missing.StatusCode != http.StatusNotFound || !strings.Contains(missingBody, `content="noindex, nofollow"`) {
		t.Fatalf("missing %d %s", missing.StatusCode, missingBody)
	}
	img, err := http.Get(ts.URL + "/og.png")
	if err != nil {
		t.Fatal(err)
	}
	imgBody := readBody(img)
	if img.StatusCode != http.StatusOK || imgBody != "png-bytes" {
		t.Fatalf("og image %d %s", img.StatusCode, imgBody)
	}
}

func TestPublicFaviconAndLoggedOutLinks(t *testing.T) {
	web := filepath.Clean(filepath.Join("..", "..", "..", "web"))
	index, err := os.ReadFile(filepath.Join(web, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	icon, err := os.ReadFile(filepath.Join(web, "public", "favicon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), index, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "favicon.ico"), icon, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := New(config.Config{WebRoot: dir, PublicURL: "https://jobs.ikr.one"}, store.NewMemory(), blob.NewMemory(), cache.NewMemory(), realtime.New())
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	login := getBody(t, ts.URL+"/login")
	for _, want := range []string{
		`<link rel="icon" href="/favicon.ico" sizes="any">`,
		`href="/jobos.svg"`,
		`href="/favicon-32.png"`,
		`href="/icon-192.png"`,
		`href="/apple-touch-icon.png"`,
		`href="https://ikr.one/"`,
		`href="https://github.com/unownone/jobos"`,
		`href="https://ikr.one/projects/jobos/"`,
		`href="https://resumes.ikr.one/"`,
		`href="https://resume.ikr.one/"`,
		`href="https://hire-a-cat.com/"`,
	} {
		if !strings.Contains(login, want) {
			t.Fatalf("logged-out html missing %s in %s", want, login)
		}
	}
	if strings.Contains(login, `rel="nofollow"`) || strings.Contains(login, `rel="noreferrer"`) {
		t.Fatalf("logged-out html used nofollow %s", login)
	}

	res, err := http.Get(ts.URL + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("favicon status %d", res.StatusCode)
	}
	ctype := res.Header.Get("Content-Type")
	if !strings.Contains(ctype, "icon") {
		t.Fatalf("favicon content-type %s", ctype)
	}
	raw := []byte(body)
	if len(raw) < 6 || binary.LittleEndian.Uint16(raw[0:2]) != 0 || binary.LittleEndian.Uint16(raw[2:4]) != 1 {
		t.Fatalf("favicon is not an ICO")
	}
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if count != 3 || len(raw) < 6+count*16 {
		t.Fatalf("favicon image count %d", count)
	}
	got := map[int]bool{}
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(raw[off])
		h := int(raw[off+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		got[w] = h == w
	}
	for _, size := range []int{16, 32, 48} {
		if !got[size] {
			t.Fatalf("favicon missing %dx%d", size, size)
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
