package boardsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublishUsesMaxTransform(t *testing.T) {
	tokenCalls, commitCalls := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenCalls++
			if r.Header.Get("Metadata-Flavor") != "Google" {
				t.Error("missing metadata header")
			}
			_, _ = w.Write([]byte(`{"access_token":"abc","expires_in":3600}`))
		case "/v1/projects/p/databases/(default)/documents:commit":
			commitCalls++
			if r.Header.Get("Authorization") != "Bearer abc" {
				t.Error("missing bearer token")
			}
			var body struct {
				Writes []struct {
					Transform struct {
						Document        string `json:"document"`
						FieldTransforms []struct {
							Path string            `json:"fieldPath"`
							Max  map[string]string `json:"maximum"`
						} `json:"fieldTransforms"`
					} `json:"transform"`
				} `json:"writes"`
			}
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
				t.Error(e)
			}
			if len(body.Writes) != 1 || body.Writes[0].Transform.Document != "projects/p/databases/(default)/documents/jobosBoardSignals/user_1" || body.Writes[0].Transform.FieldTransforms[0].Path != "revision" || body.Writes[0].Transform.FieldTransforms[0].Max["integerValue"] != []string{"42", "7"}[commitCalls-1] {
				t.Errorf("unexpected transform: %+v", body)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := NewPublisher("p")
	p.client = srv.Client()
	p.tokenURL = srv.URL + "/token"
	// Route both calls through the mock server while retaining the REST URL path.
	p.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		u := *r.URL
		u.Scheme = "http"
		u.Host = strings.TrimPrefix(srv.URL, "http://")
		r.URL = &u
		return http.DefaultTransport.RoundTrip(r)
	})
	if err := p.Publish(context.Background(), "user_1", 42); err != nil {
		t.Fatal(err)
	}
	if err := p.Publish(context.Background(), "user_1", 7); err != nil {
		t.Fatal(err)
	}
	if tokenCalls != 1 || commitCalls != 2 {
		t.Fatalf("token=%d commits=%d", tokenCalls, commitCalls)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublishRejectsInvalidUID(t *testing.T) {
	p := NewPublisher("p")
	if err := p.Publish(context.Background(), "../x", 1); err == nil {
		t.Fatal("expected invalid UID error")
	}
}
