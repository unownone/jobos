// Package config loads Hub process settings. Empty URLs mean the matching
// driver stays off: memory database, no cache, in-process blobs.
package config

import (
	"net"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Addr        string
	PublicURL   string
	RepoRoot    string
	WebRoot     string
	DatabaseURL string
	// MigrateOnStart applies pending migrations before serving. Default false.
	MigrateOnStart bool

	RedisURL string

	BlobDriver     string
	BlobRoot       string
	S3Endpoint     string
	S3Region       string
	S3Bucket       string
	S3AccessKey    string
	S3SecretKey    string
	S3UsePathStyle bool

	CompatTokens   map[string]string
	BootstrapToken string

	// OpenSignup allows accounts after the first admin exists. Defaults to true
	// when Firebase Auth is configured and false otherwise unless OPEN_SIGNUP is set.
	OpenSignup          bool
	FirestoreBoardSync  bool
	FirebaseAuthEnabled bool
	FirebaseWebAppID    string
	FirebaseProjectID   string
	FirebaseAPIKey      string
	// CORSOrigins is a strict allow-list. Empty means no cross-origin cookies.
	CORSOrigins []string

	// PostHogKey enables server-side capture for backend-only actions such as MCP.
	// Empty disables capture. This is the public project token, not a personal key.
	PostHogKey  string
	PostHogHost string
}

func Load() Config {
	firebaseAuth := envOn("FIREBASE_AUTH_ENABLED")
	firebaseProject := strings.TrimSpace(os.Getenv("FIREBASE_PROJECT_ID"))
	firebaseAPIKey := strings.TrimSpace(os.Getenv("FIREBASE_API_KEY"))
	firebaseConfigured := firebaseAuth || firebaseProject != "" || firebaseAPIKey != ""
	cfg := Config{
		Addr:                listenAddr(),
		PublicURL:           publicURLFromEnv(),
		RepoRoot:            env("HUB_REPO_ROOT", "/opt/jobos"),
		WebRoot:             webRoot(),
		DatabaseURL:         strings.TrimSpace(os.Getenv("DATABASE_URL")),
		MigrateOnStart:      envOn("HUB_MIGRATE_ON_START"),
		RedisURL:            strings.TrimSpace(os.Getenv("REDIS_URL")),
		BlobDriver:          blobDriver(),
		BlobRoot:            env("BLOB_ROOT", "/tmp/jobos-blobs"),
		S3Endpoint:          strings.TrimSpace(os.Getenv("S3_ENDPOINT")),
		S3Region:            env("S3_REGION", "us-east-1"),
		S3Bucket:            env("S3_BUCKET", "jobos"),
		S3AccessKey:         os.Getenv("S3_ACCESS_KEY"),
		S3SecretKey:         os.Getenv("S3_SECRET_KEY"),
		S3UsePathStyle:      env("S3_USE_PATH_STYLE", "true") != "false",
		CompatTokens:        map[string]string{},
		BootstrapToken:      strings.TrimSpace(os.Getenv("HUB_BOOTSTRAP_TOKEN")),
		FirestoreBoardSync:  envOn("FIRESTORE_BOARD_SYNC"),
		FirebaseAuthEnabled: firebaseAuth,
		FirebaseWebAppID:    strings.TrimSpace(os.Getenv("FIREBASE_WEB_APP_ID")),
		FirebaseProjectID:   firebaseProject,
		FirebaseAPIKey:      firebaseAPIKey,
		OpenSignup:          envOnDefault("OPEN_SIGNUP", firebaseConfigured),
		CORSOrigins:         splitComma(os.Getenv("HUB_CORS_ORIGINS")),
		PostHogKey:          strings.TrimSpace(os.Getenv("POSTHOG_KEY")),
		PostHogHost:         env("POSTHOG_HOST", "https://eu.i.posthog.com"),
	}
	for role, key := range map[string]string{
		"discovery":   "BOARD_TOKEN_DISCOVERY",
		"apply":       "BOARD_TOKEN_APPLY",
		"outreach":    "BOARD_TOKEN_OUTREACH",
		"admin":       "BOARD_TOKEN_ADMIN",
		"maintenance": "BOARD_TOKEN_MAINTENANCE",
	} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			cfg.CompatTokens[role] = v
		}
	}
	return cfg
}

func envOn(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func envOnDefault(key string, fallback bool) bool {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	return envOn(key)
}

func splitComma(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func env(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return v
}

// listenAddr keeps legacy BOARD_HOST/BOARD_PORT (Coolify hub compose) working.
// HUB_ADDR wins, then Railway PORT, then BOARD_*, then :8787 (root Dockerfile).
func listenAddr() string {
	if addr := strings.TrimSpace(os.Getenv("HUB_ADDR")); addr != "" {
		if !strings.Contains(addr, ":") {
			return ":" + addr
		}
		return addr
	}
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		return ":" + port
	}
	if port := strings.TrimSpace(os.Getenv("BOARD_PORT")); port != "" {
		host := strings.TrimSpace(os.Getenv("BOARD_HOST"))
		if host == "" || host == "0.0.0.0" {
			return ":" + port
		}
		return host + ":" + port
	}
	return ":8787"
}

// webRoot prefers HUB_WEB_ROOT. An empty override still falls back to the image
// path so Coolify/host env wipes do not serve a bare Gin 404 for `/`.
func webRoot() string {
	if v := strings.TrimSpace(os.Getenv("HUB_WEB_ROOT")); v != "" {
		return v
	}
	fallback := "/opt/jobos/web"
	if info, err := os.Stat(filepath.Join(fallback, "index.html")); err == nil && !info.IsDir() {
		return fallback
	}
	return ""
}

// blobDriver accepts the legacy BLOB_ADAPTER name used by Coolify hub envs.
func blobDriver() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BLOB_DRIVER"))); v != "" {
		return v
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BLOB_ADAPTER"))); v != "" {
		return v
	}
	return "memory"
}

// publicURLFromEnv prefers HUB_PUBLIC_URL. Coolify / compose often set only
// HUB_PUBLIC_HOST (hostname or host:port); turn that into an absolute origin so
// invite join links are shareable outside the Cloud Run *.run.app hostname.
//
// Scheme rules (invite join_url must be pasteable by agents):
//   - explicit http(s):// in HUB_PUBLIC_HOST wins
//   - IPv6 literals are bracketed before :80/:443 handling (::1 → http://[::1])
//   - :443 → https, :80 or any other host:port → http
//   - bare localhost / loopback / IP → http
//   - bare DNS name (ikr.one) → https (prod default when operators omit the scheme)
func publicURLFromEnv() string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("HUB_PUBLIC_URL")), "/"); v != "" {
		return v
	}
	host := strings.TrimSpace(os.Getenv("HUB_PUBLIC_HOST"))
	if host == "" {
		return ""
	}
	host = strings.TrimRight(host, "/")
	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		return strings.TrimRight(host, "/")
	}
	host, scheme := hostAndScheme(host)
	return scheme + "://" + host
}

// hostAndScheme normalizes a schemeless HUB_PUBLIC_HOST into host[/port] + scheme.
// Bracket IPv6 before port-suffix handling so values like fe80::443 are not mangled.
func hostAndScheme(host string) (string, string) {
	if strings.HasPrefix(host, "[") {
		if h, port, err := net.SplitHostPort(host); err == nil {
			switch port {
			case "80":
				return bracketIPLiteral(h), "http"
			case "443":
				return bracketIPLiteral(h), "https"
			default:
				return host, "http"
			}
		}
		inner := strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
		if net.ParseIP(inner) != nil {
			return "[" + inner + "]", "http"
		}
		return host, "https"
	}

	// Unbracketed IPv6 (two+ colons). Must bracket before IPv4-style :80/:443 suffixes.
	if strings.Count(host, ":") >= 2 {
		if net.ParseIP(host) != nil {
			return "[" + host + "]", "http"
		}
		return host, "http"
	}

	scheme := "https"
	switch {
	case strings.HasSuffix(host, ":80"):
		host = strings.TrimSuffix(host, ":80")
		scheme = "http"
	case strings.HasSuffix(host, ":443"):
		host = strings.TrimSuffix(host, ":443")
		scheme = "https"
	case strings.Contains(host, ":"):
		// 127.0.0.1:8787 / DNS:port stay http.
		scheme = "http"
	case isLoopbackOrIP(host):
		scheme = "http"
	}
	return host, scheme
}

func bracketIPLiteral(host string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]"
	}
	return host
}

func isLoopbackOrIP(host string) bool {
	h := strings.Trim(host, "[]")
	switch strings.ToLower(h) {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return true
	}
	// Digits-and-dots IPv4, or any remaining colon → treat as IP (http).
	if strings.Count(h, ".") == 3 {
		ok := true
		for _, p := range strings.Split(h, ".") {
			if p == "" {
				ok = false
				break
			}
			for _, c := range p {
				if c < '0' || c > '9' {
					ok = false
					break
				}
			}
			if !ok {
				break
			}
		}
		if ok {
			return true
		}
	}
	return strings.Contains(h, ":")
}
