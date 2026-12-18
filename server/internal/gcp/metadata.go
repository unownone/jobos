// Package gcp provides portable Google Cloud authentication via Application
// Default Credentials (supporting both Cloud Run metadata and external WIF)
// and metadata helpers used by the Hub.
package gcp

import (
	"context"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const Metadata = "http://metadata.google.internal/computeMetadata/v1/"
const CloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"

// DefaultTokenSource returns a reusable, auto-refreshing OAuth2 TokenSource
// backed by Application Default Credentials (GCE metadata or external WIF).
func DefaultTokenSource(ctx context.Context) (oauth2.TokenSource, string, error) {
	creds, err := google.FindDefaultCredentials(ctx, CloudPlatformScope)
	if err != nil {
		return nil, "", err
	}
	return oauth2.ReuseTokenSource(nil, creds.TokenSource), creds.ProjectID, nil
}
