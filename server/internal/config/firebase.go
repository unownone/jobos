package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/unownone/jobos/server/internal/gcp"
	"golang.org/x/oauth2"
)

// ResolveFirebase runs once per server process, never in the migration job.
// Keep explicit web configuration usable outside Google Cloud.
func (c *Config) ResolveFirebase(ctx context.Context) error {
	if !c.FirebaseAuthEnabled || (c.FirebaseAPIKey != "" && c.FirebaseProjectID != "") {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c.discoverFirebase(ctx, client, nil)
}

var firebaseProject = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
var firebaseWebID = regexp.MustCompile(`^[A-Za-z0-9:_-]+$`)

func (c *Config) discoverFirebase(ctx context.Context, client *http.Client, tokenSource oauth2.TokenSource) error {
	project := c.FirebaseProjectID
	var adcProject string
	if tokenSource == nil {
		ts, pid, err := gcp.DefaultTokenSource(ctx)
		if err != nil {
			if project == "" {
				// Preserve legacy metadata-only project lookup error context when ADC is unavailable.
				if _, metaErr := readMetadataProjectID(ctx, client); metaErr != nil {
					return metaErr
				}
			}
			return fmt.Errorf("get runtime service account token: %w", err)
		}
		tokenSource = ts
		adcProject = pid
	}
	if project == "" {
		project = adcProject
	}
	if project == "" {
		var err error
		project, err = readMetadataProjectID(ctx, client)
		if err != nil {
			return err
		}
	}
	if !firebaseProject.MatchString(project) {
		return errors.New("invalid Firebase project ID")
	}
	if c.FirebaseAPIKey != "" {
		c.FirebaseProjectID = project
		return nil
	}
	tok, err := tokenSource.Token()
	if err != nil || tok.AccessToken == "" {
		if err == nil {
			err = errors.New("empty access token")
		}
		return fmt.Errorf("get runtime service account token: %w", err)
	}
	token := tok.AccessToken
	base := "https://firebase.googleapis.com/v1beta1/projects/" + project + "/webApps"
	get := func(path string, dst any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("Firebase Management API returned HTTP %d for project %s; check API enablement and runtime IAM", resp.StatusCode, project)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst)
	}
	id := c.FirebaseWebAppID
	if id == "" {
		var list struct {
			Apps []struct {
				AppID string `json:"appId"`
			}
			NextPageToken string
		}
		if err := get("?pageSize=2", &list); err != nil {
			return err
		}
		if len(list.Apps) == 0 {
			return errors.New("register a Firebase web app in the selected project")
		}
		if len(list.Apps) != 1 || list.NextPageToken != "" {
			return errors.New("multiple Firebase web apps found; set FIREBASE_WEB_APP_ID")
		}
		id = list.Apps[0].AppID
	}
	if !firebaseWebID.MatchString(id) {
		return errors.New("invalid Firebase web app ID")
	}
	var web struct{ ProjectID, AppID, APIKey string }
	if err := get("/"+url.PathEscape(id)+"/config", &web); err != nil {
		return err
	}
	if web.ProjectID != project || web.AppID != id || strings.TrimSpace(web.APIKey) == "" {
		return errors.New("incomplete or mismatched Firebase web configuration")
	}
	c.FirebaseProjectID, c.FirebaseAPIKey = project, web.APIKey
	return nil
}

func readMetadataProjectID(ctx context.Context, client *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gcp.Metadata+"project/project-id", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("read Cloud Run project: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		return "", errors.New("could not read Cloud Run project ID")
	}
	return strings.TrimSpace(string(data)), nil
}
