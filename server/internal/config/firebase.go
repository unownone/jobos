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
	return c.discoverFirebase(ctx, client)
}

var firebaseProject = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
var firebaseWebID = regexp.MustCompile(`^[A-Za-z0-9:_-]+$`)

func (c *Config) discoverFirebase(ctx context.Context, client *http.Client) error {
	project := c.FirebaseProjectID
	if project == "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, gcp.Metadata+"project/project-id", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Metadata-Flavor", "Google")
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("read Cloud Run project: %w", err)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			return errors.New("could not read Cloud Run project ID")
		}
		project = strings.TrimSpace(string(data))
	}
	if !firebaseProject.MatchString(project) {
		return errors.New("invalid Firebase project ID")
	}
	if c.FirebaseAPIKey != "" {
		c.FirebaseProjectID = project
		return nil
	}
	token, _, err := gcp.Token(ctx, client, gcp.TokenURL)
	if err != nil {
		return fmt.Errorf("get runtime service account token: %w", err)
	}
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
