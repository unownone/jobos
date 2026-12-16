package boardsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"
)

const metadataTokenURL = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"

var uidPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type Publisher struct {
	projectID   string
	client      *http.Client
	tokenURL    string
	mu          sync.Mutex
	token       string
	tokenExpiry time.Time
}

func NewPublisher(projectID string) *Publisher {
	return &Publisher{projectID: projectID, client: &http.Client{Timeout: 10 * time.Second}, tokenURL: metadataTokenURL}
}
func (p *Publisher) accessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Add(time.Minute).Before(p.tokenExpiry) {
		return p.token, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.tokenURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("metadata token endpoint: %s", resp.Status)
	}
	var data struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil {
		return "", err
	}
	if data.AccessToken == "" || data.ExpiresIn <= 0 {
		return "", errors.New("metadata returned invalid access token")
	}
	p.token = data.AccessToken
	p.tokenExpiry = time.Now().Add(time.Duration(data.ExpiresIn) * time.Second)
	return p.token, nil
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
	token, err := p.accessToken(ctx)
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
