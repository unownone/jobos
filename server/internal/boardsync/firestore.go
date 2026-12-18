package boardsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/unownone/jobos/server/internal/gcp"
	"golang.org/x/oauth2"
)

var uidPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type Publisher struct {
	projectID   string
	client      *http.Client
	mu          sync.Mutex
	tokenSource oauth2.TokenSource
}

func NewPublisher(projectID string) *Publisher {
	return &Publisher{projectID: projectID, client: &http.Client{Timeout: 10 * time.Second}}
}

func NewPublisherWithTokenSource(projectID string, ts oauth2.TokenSource) *Publisher {
	if ts != nil {
		ts = oauth2.ReuseTokenSource(nil, ts)
	}
	return &Publisher{
		projectID:   projectID,
		client:      &http.Client{Timeout: 10 * time.Second},
		tokenSource: ts,
	}
}

func (p *Publisher) accessToken() (string, error) {
	p.mu.Lock()
	ts := p.tokenSource
	if ts == nil {
		var err error
		ts, _, err = gcp.DefaultTokenSource(context.Background())
		if err != nil {
			p.mu.Unlock()
			return "", err
		}
		p.tokenSource = ts
	}
	p.mu.Unlock()
	tok, err := ts.Token()
	if err != nil {
		return "", err
	}
	if tok.AccessToken == "" {
		return "", errors.New("empty access token")
	}
	return tok.AccessToken, nil
}

func (p *Publisher) Publish(ctx context.Context, uid string, revision int64) error {
	if p.projectID == "" {
		return errors.New("Firestore project ID is required")
	}
	if !uidPattern.MatchString(uid) {
		return errors.New("invalid Firebase UID")
	}
	if revision < 0 {
		return errors.New("revision must be nonnegative")
	}
	token, err := p.accessToken()
	if err != nil {
		return err
	}
	name := fmt.Sprintf("projects/%s/databases/(default)/documents/jobosBoardSignals/%s", url.PathEscape(p.projectID), url.PathEscape(uid))
	body, err := json.Marshal(map[string]any{"writes": []any{map[string]any{"transform": map[string]any{"document": name, "fieldTransforms": []any{map[string]any{"fieldPath": "revision", "maximum": map[string]string{"integerValue": strconv.FormatInt(revision, 10)}}}}}}})
	if err != nil {
		return err
	}
	endpoint := "https://firestore.googleapis.com/v1/projects/" + url.PathEscape(p.projectID) + "/databases/(default)/documents:commit"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Firestore commit failed: %s", resp.Status)
	}
	return nil
}
