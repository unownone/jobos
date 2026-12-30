package config

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type discoveryTransport func(*http.Request) (*http.Response, error)

func (f discoveryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFirebaseDiscovery(t *testing.T) {
	const appID = "1:123:web:abc"
	const base = "/v1beta1/projects/demo-project/webApps"
	for _, tc := range []struct {
		name, app, apps, web string
		status               int
		wantErr              bool
	}{
		{"single", "", "", "", 200, false},
		{"explicit", appID, "", "", 200, false},
		{"missing", "", "{}", "", 200, true},
		{"ambiguous", "", "{\"apps\":[{},{}]}", "", 200, true},
		{"paginated", "", "{\"apps\":[{}],\"nextPageToken\":\"more\"}", "", 200, true},
		{"wrong project", "", "", `{"projectId":"different","appId":"1:123:web:abc","apiKey":"public"}`, 200, true},
		{"denied", "", "", "", 403, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{FirebaseAuthEnabled: true, FirebaseWebAppID: tc.app}
			client := &http.Client{Transport: discoveryTransport(func(r *http.Request) (*http.Response, error) {
				status := 200
				var body string
				switch r.URL.Host {
				case "metadata.google.internal":
					if r.Header.Get("Metadata-Flavor") != "Google" || r.Header.Get("Authorization") != "" {
						t.Fatal("bad metadata headers")
					}
					switch r.URL.Path {
					case "/computeMetadata/v1/project/project-id":
						body = "demo-project"
					case "/computeMetadata/v1/instance/service-accounts/default/token":
						body = `{"access_token":"private","expires_in":3600}`
					default:
						t.Fatal(r.URL)
					}
				case "firebase.googleapis.com":
					if r.URL.Scheme != "https" || r.Header.Get("Authorization") != "Bearer private" {
						t.Fatal("missing runtime credentials")
					}
					status = tc.status
					switch r.URL.Path {
					case base:
						if tc.app != "" {
							t.Fatal("unexpected list")
						}
						body = tc.apps
						if body == "" {
							body = `{"apps":[{"appId":"1:123:web:abc"}]}`
						}
					case base + "/" + appID + "/config":
						body = tc.web
						if body == "" {
							body = `{"appId":"1:123:web:abc","projectId":"demo-project","apiKey":"public"}`
						}
					default:
						t.Fatal(r.URL)
					}
				default:
					t.Fatal(r.URL)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			err := cfg.discoverFirebase(context.Background(), client)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected result %v", err)
			}
			if err != nil {
				if cfg.FirebaseProjectID != "" || cfg.FirebaseAPIKey != "" || strings.Contains(err.Error(), "private") {
					t.Fatal("failed discovery leaked configuration")
				}
			} else if cfg.FirebaseProjectID != "demo-project" || cfg.FirebaseAPIKey != "public" {
				t.Fatal("incorrect public config")
			}
		})
	}
}
func TestFirebaseDiscoveryOptIn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, cfg := range []Config{{}, {FirebaseAuthEnabled: true, FirebaseAPIKey: "manual", FirebaseProjectID: "demo-project"}} {
		if err := cfg.ResolveFirebase(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenSignupDefaults(t *testing.T) {
	unset := func(t *testing.T, key string) {
		t.Helper()
		prev, ok := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(key, prev)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}

	cases := []struct {
		name         string
		authEnabled  string
		projectID    string
		apiKey       string
		openSignup   string
		setOpenEnv   bool
		wantOpen     bool
	}{
		{"password-only default", "", "", "", "", false, false},
		{"password-only explicit true", "", "", "", "true", true, true},
		{"firebase enabled flag unset open signup", "true", "", "", "", false, true},
		{"firebase project and key unset open signup", "", "demo-project", "key", "", false, true},
		{"firebase enabled flag empty open signup", "true", "", "", "", true, true},
		{"firebase enabled flag explicit false", "true", "", "", "false", true, false},
		{"firebase enabled flag explicit 0", "true", "", "", "0", true, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FIREBASE_AUTH_ENABLED", tc.authEnabled)
			t.Setenv("FIREBASE_PROJECT_ID", tc.projectID)
			t.Setenv("FIREBASE_API_KEY", tc.apiKey)
			if tc.setOpenEnv {
				t.Setenv("OPEN_SIGNUP", tc.openSignup)
			} else {
				unset(t, "OPEN_SIGNUP")
			}
			if got := Load().OpenSignup; got != tc.wantOpen {
				t.Fatalf("Load().OpenSignup = %v, want %v", got, tc.wantOpen)
			}
		})
	}
}
