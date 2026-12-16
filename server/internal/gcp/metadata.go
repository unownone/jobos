// Package gcp provides the metadata operations used by the Hub on Cloud Run.
package gcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const Metadata = "http://metadata.google.internal/computeMetadata/v1/"
const TokenURL = Metadata + "instance/service-accounts/default/token"

func Token(ctx context.Context, client *http.Client, endpoint string) (string, time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := client.Do(req)
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", time.Time{}, fmt.Errorf("metadata token endpoint: %s", resp.Status)
	}
	var data struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil {
		return "", time.Time{}, err
	}
	if data.AccessToken == "" || data.ExpiresIn <= 0 {
		return "", time.Time{}, errors.New("metadata returned invalid access token")
	}
	return data.AccessToken, time.Now().Add(time.Duration(data.ExpiresIn) * time.Second), nil
}
