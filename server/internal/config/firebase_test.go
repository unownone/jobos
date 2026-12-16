package config

import (
	"context"
	"io"
	"net/http"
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
