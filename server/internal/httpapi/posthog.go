package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/unownone/jobos/server/internal/agentflow"
)

const posthogCaptureTimeout = 3 * time.Second

func analyticsEnvironmentFromPublicURL(publicURL string) string {
	raw := strings.TrimSpace(publicURL)
	if raw == "" {
		return "development"
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "preview"
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	switch host {
	case "jobs.ikr.one":
		return "production"
	case "localhost", "127.0.0.1", "::1":
		return "development"
	default:
		if host == "" {
			return "development"
		}
		return "preview"
	}
}

func skipMCPAnalytics(tool string) bool {
	switch tool {
	case "heartbeat", "poll_events":
		return true
	default:
		return false
	}
}

func (s *Server) captureMCPTool(grant agentflow.Grant, tool, outcome string) {
	if strings.TrimSpace(s.Cfg.PostHogKey) == "" || skipMCPAnalytics(tool) {
		return
	}
	go s.sendMCPToolCapture(grant, tool, outcome)
}

func (s *Server) sendMCPToolCapture(grant agentflow.Grant, tool, outcome string) {
	lookupCtx, cancelLookup := context.WithTimeout(context.Background(), posthogCaptureTimeout)
	defer cancelLookup()
	distinctID, identified := s.analyticsDistinctID(lookupCtx, grant)
	if distinctID == "" {
		return
	}
	host := strings.TrimRight(strings.TrimSpace(s.Cfg.PostHogHost), "/")
	if host == "" {
		host = "https://eu.i.posthog.com"
	}
	properties := map[string]any{
		"product":      "jobos",
		"product_name": "jobOS",
		"app_domain":   "jobs.ikr.one",
		"environment":  analyticsEnvironmentFromPublicURL(s.Cfg.PublicURL),
		"site_section": "agents",
		"source":       "mcp",
		"tool":         tool,
		"outcome":      outcome,
		"$lib":         "jobos-hub",
	}
	if !identified {
		properties["$process_person_profile"] = false
	}
	payload, err := json.Marshal(map[string]any{
		"api_key":     s.Cfg.PostHogKey,
		"event":       "mcp_tool_call",
		"distinct_id": distinctID,
		"properties":  properties,
	})
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(lookupCtx, http.MethodPost, host+"/i/v0/e/", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	_ = res.Body.Close()
}

func (s *Server) analyticsDistinctID(ctx context.Context, grant agentflow.Grant) (string, bool) {
	if grant.UserID != "" {
		if stored, err := s.DB.FirebaseUID(ctx, grant.UserID); err == nil {
			if uid := rawFirebaseUID(stored, s.Cfg.FirebaseProjectID); uid != "" {
				return uid, true
			}
		}
	}
	if grant.AccountID != "" {
		return "account:" + grant.AccountID, false
	}
	return "", false
}
