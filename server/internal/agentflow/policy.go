package agentflow

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"regexp"
	"strings"
)

const (
	LaneFind     = "find"
	LaneApply    = "apply"
	LaneOutreach = "outreach"
	FindCap      = 12
)

var (
	laneNeeds = map[string][]string{
		LaneFind:     {"browser"},
		LaneApply:    {"browser"},
		LaneOutreach: {"email"},
	}
	laneSkill = map[string]string{
		LaneFind:     "job-discovery",
		LaneApply:    "job-apply",
		LaneOutreach: "job-outreach",
	}
	pkceVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

type Capabilities struct {
	Browser   bool `json:"browser"`
	WebSearch bool `json:"web_search"`
	Email     bool `json:"email"`
	Reported  bool `json:"reported"`
}

type SessionView struct {
	Lanes        []string
	Capabilities Capabilities
}

type JobView struct {
	ExpiresAt string
	Freshness string
	ID        string
	Status    string
	Stopped   bool
	Sources   []string
	Company   string
	Title     string
	ApplyKind string
}

func NormalizeLane(raw string) string {
	key := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), " ", "_"), "-", "_")
	switch key {
	case "find", "discovery", "source":
		return LaneFind
	case "apply", "application":
		return LaneApply
	case "outreach":
		return LaneOutreach
	default:
		return ""
	}
}

func EvaluateLane(session SessionView, lane string) map[string]any {
	canonical := NormalizeLane(lane)
	lanes := session.Lanes
	if lanes == nil {
		lanes = []string{}
	}
	caps := session.Capabilities
	if canonical == "" {
		return map[string]any{
			"can": false, "lane": lane, "reason": "unknown_lane", "missing": []string{}, "lanes": lanes,
			"instruction": "Lanes are find, apply, and outreach. Ask the human which of those this session should run.",
		}
	}
	needs := laneNeeds[canonical]
	if !caps.Reported {
		return map[string]any{
			"can": false, "lane": canonical, "reason": "capabilities_not_reported", "missing": needs, "lanes": lanes,
			"instruction": "Call report_capabilities with the truth for this client. browser is true only when you can drive a real browser. email is true only when a mailbox is connected. Then call evaluate_lane again.",
		}
	}
	var missing []string
	for _, need := range needs {
		if need == "browser" && !caps.Browser || need == "email" && !caps.Email {
			missing = append(missing, need)
		}
	}
	if len(missing) > 0 {
		hints := map[string]string{
			"browser": "Find and apply need a browser in this client. Say so to the human and stop this lane.",
			"email":   "Outreach needs a connected mailbox. Say so to the human and stop this lane.",
		}
		parts := make([]string, 0, len(missing))
		for _, item := range missing {
			parts = append(parts, hints[item])
		}
		return map[string]any{
			"can": false, "lane": canonical, "reason": "missing_" + strings.Join(missing, "_"), "missing": missing, "lanes": lanes,
			"capabilities": caps, "instruction": strings.Join(parts, " "),
		}
	}
	return map[string]any{
		"can": true, "lane": canonical, "reason": "ready", "missing": []string{}, "lanes": lanes,
		"capabilities": caps, "skill": laneSkill[canonical],
		"instruction": "You can run " + canonical + ". Read " + laneSkill[canonical] + " and start_loop if you have not already.",
	}
}

// Restrict reserved client names to their official callback destinations.
// This does not authenticate the registrant or waive consent.
var (
	chatGPTCallback        = regexp.MustCompile(`^https://chatgpt\.com/(connector_platform_oauth_redirect|connector/oauth/[A-Za-z0-9_-]+)$`)
	openAIAppsCallback     = regexp.MustCompile(`^https://platform\.openai\.com/apps-manage/oauth$`)
	codexConnectorCallback = regexp.MustCompile(`^codex://connector/oauth_callback$`)
	claudeAICallback       = regexp.MustCompile(`^https://claude\.ai/api/mcp/auth_callback$`)
	claudeComCallback      = regexp.MustCompile(`^https://claude\.com/api/mcp/auth_callback$`)
	claudeNativeCallback   = regexp.MustCompile(`^claude://claude\.ai/(mcp-auth-callback/sdk|settings/connectors)$`)
)

func KnownClientCallbacksAllowed(name string, redirects []string) bool {
	if len(redirects) == 0 {
		return false
	}
	var allowed []*regexp.Regexp
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "chatgpt", "openai":
		allowed = []*regexp.Regexp{chatGPTCallback, openAIAppsCallback, codexConnectorCallback}
	case "claude", "claude desktop", "anthropic":
		allowed = []*regexp.Regexp{claudeAICallback, claudeComCallback, claudeNativeCallback}
	default:
		return false
	}
	for _, uri := range redirects {
		text := strings.TrimSpace(uri)
		matched := false
		for _, re := range allowed {
			if re.MatchString(text) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func RedirectURIAllowed(uri string) bool {
	text := strings.TrimSpace(uri)
	if text == "" || len(text) > 500 || strings.ContainsAny(text, "\n\r ") {
		return false
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	switch parsed.Scheme {
	case "javascript", "data", "file", "vbscript":
		return false
	case "https":
		return host != ""
	case "http":
		return host == "127.0.0.1" || host == "localhost" || host == "::1"
	default:
		return parsed.Scheme != "" && (parsed.Host != "" || parsed.Path != "")
	}
}

func PKCEVerifierOK(verifier string) bool {
	return pkceVerifier.MatchString(verifier)
}

func PKCSES256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return strings.TrimRight(base64.URLEncoding.EncodeToString(sum[:]), "=")
}

func WithQuery(uri string, extra map[string]string) string {
	parsed, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	q := parsed.Query()
	for key, value := range extra {
		q.Set(key, value)
	}
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
