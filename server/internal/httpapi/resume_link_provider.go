package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var resumeProviderHTTP = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type resumeProvider struct {
	Origin   string
	Redirect string
	Key      []byte
	ClientID string
}

func (p resumeProvider) resource() string { return p.Origin + "/mcp" }

type resumeOAuthMetadata struct {
	Issuer           string   `json:"issuer"`
	Authorization    string   `json:"authorization_endpoint"`
	Token            string   `json:"token_endpoint"`
	Register         string   `json:"registration_endpoint"`
	Revoke           string   `json:"revocation_endpoint"`
	ChallengeMethods []string `json:"code_challenge_methods_supported"`
	GrantTypes       []string `json:"grant_types_supported"`
	Scopes           []string `json:"scopes_supported"`
	IssuerResponse   bool     `json:"authorization_response_iss_parameter_supported"`
}

func (p resumeProvider) discover(ctx context.Context) (resumeOAuthMetadata, error) {
	var resource struct {
		Resource string   `json:"resource"`
		Issuers  []string `json:"authorization_servers"`
	}
	_, err := resumeProviderRequest(ctx, http.MethodGet, p.Origin+"/.well-known/oauth-protected-resource/mcp", "", "", nil, "", "", &resource)
	if err != nil || resource.Resource != p.resource() || !resumeIncludes(resource.Issuers, p.Origin) {
		return resumeOAuthMetadata{}, errResumeProvider
	}
	var m resumeOAuthMetadata
	_, err = resumeProviderRequest(ctx, http.MethodGet, p.Origin+"/.well-known/oauth-authorization-server", "", "", nil, "", "", &m)
	if err != nil || m.Issuer != p.Origin || !m.IssuerResponse || !resumeIncludes(m.ChallengeMethods, "S256") || !resumeIncludes(m.GrantTypes, "authorization_code") {
		return resumeOAuthMetadata{}, errResumeProvider
	}
	for _, endpoint := range []string{m.Authorization, m.Token, m.Register, m.Revoke} {
		if endpoint == "" && (endpoint == m.Register || endpoint == m.Revoke) {
			continue
		}
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme+"://"+u.Host != p.Origin || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.Path == "" {
			return resumeOAuthMetadata{}, errResumeProvider
		}
	}
	if m.Authorization == "" || m.Token == "" {
		return resumeOAuthMetadata{}, errResumeProvider
	}
	return m, nil
}

type resumeTokens struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	Type      string `json:"token_type"`
	Scope     string `json:"scope"`
	ExpiresIn int64  `json:"expires_in"`
}

func (p resumeProvider) exchange(ctx context.Context, m resumeOAuthMetadata, clientID string, form url.Values, expected []string) (resumeTokens, error) {
	form.Set("client_id", clientID)
	form.Set("resource", p.resource())
	var tokens resumeTokens
	_, err := resumeProviderRequest(ctx, http.MethodPost, m.Token, "application/x-www-form-urlencoded", "", strings.NewReader(form.Encode()), "", "", &tokens)
	if err != nil || !strings.EqualFold(tokens.Type, "Bearer") || tokens.ExpiresIn < 1 || tokens.ExpiresIn > 86400 || tokens.Access == "" {
		return tokens, errResumeProvider
	}
	scopes := strings.Fields(tokens.Scope)
	if len(scopes) != len(expected) {
		return tokens, errResumeProvider
	}
	for _, scope := range expected {
		if !resumeIncludes(scopes, scope) {
			return tokens, errResumeProvider
		}
	}
	return tokens, nil
}

func (p resumeProvider) revoke(ctx context.Context, m resumeOAuthMetadata, clientID string, tokens resumeTokens) error {
	if m.Revoke == "" || (tokens.Access == "" && tokens.Refresh == "") {
		return nil
	}
	token, hint := tokens.Refresh, "refresh_token"
	if token == "" {
		token, hint = tokens.Access, "access_token"
	}
	form := url.Values{"client_id": {clientID}, "resource": {p.resource()}, "token": {token}, "token_type_hint": {hint}}
	_, err := resumeProviderRequest(ctx, http.MethodPost, m.Revoke, "application/x-www-form-urlencoded", "", strings.NewReader(form.Encode()), "", "", nil)
	return err
}

func resumeIncludes(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

func resumeProviderRequest(ctx context.Context, method, endpoint, contentType, token string, body io.Reader, session, protocol string, out any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errResumeProvider
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	if protocol != "" {
		req.Header.Set("MCP-Protocol-Version", protocol)
	}
	resp, err := resumeProviderHTTP.Do(req)
	if err != nil {
		return nil, errResumeProvider
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errResumeReconnect
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errResumeProvider
	}
	if out == nil {
		return resp.Header, nil
	}
	const limit = 4 << 20
	limited := &io.LimitedReader{R: resp.Body, N: limit + 1}
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		scanner := bufio.NewScanner(limited)
		scanner.Buffer(make([]byte, 4096), limit)
		var data bytes.Buffer
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				data.WriteString(strings.TrimPrefix(line[5:], " "))
				data.WriteByte('\n')
			}
			if line == "" && data.Len() != 0 {
				var message struct{ ID json.RawMessage }
				if json.Unmarshal(data.Bytes(), &message) == nil && len(message.ID) != 0 {
					if json.Unmarshal(data.Bytes(), out) == nil {
						return resp.Header, nil
					}
					break
				}
				data.Reset()
			}
		}
		return nil, errResumeProvider
	}
	raw, err := io.ReadAll(limited)
	if err != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return nil, errResumeProvider
	}
	return resp.Header, nil
}

type resumeMCP struct {
	resource string
	token    string
	session  string
	protocol string
	nextID   int
}

func openResumeMCP(ctx context.Context, resource, token string) (*resumeMCP, error) {
	m := &resumeMCP{resource: resource, token: token}
	var version struct {
		Protocol string `json:"protocolVersion"`
	}
	headers, err := m.request(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "jobOS", "version": "1"},
	}, &version)
	if err != nil {
		return nil, err
	}
	if !resumeIncludes([]string{"2025-03-26", "2025-06-18", "2025-11-25"}, version.Protocol) {
		return nil, errResumeProvider
	}
	m.session, m.protocol = headers.Get("Mcp-Session-Id"), version.Protocol
	if _, err := m.request(ctx, "notifications/initialized", nil, nil); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *resumeMCP) request(ctx context.Context, method string, params, out any) (http.Header, error) {
	m.nextID++
	body := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		body["params"] = params
	}
	var envelope struct {
		Version string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Error   json.RawMessage `json:"error"`
		Result  json.RawMessage `json:"result"`
	}
	var target any
	if out != nil {
		body["id"] = m.nextID
		target = &envelope
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, errResumeProvider
	}
	headers, err := resumeProviderRequest(ctx, http.MethodPost, m.resource, "application/json", m.token, bytes.NewReader(raw), m.session, m.protocol, target)
	if err != nil {
		return nil, err
	}
	if out != nil && (envelope.Version != "2.0" || envelope.ID != m.nextID || len(envelope.Error) != 0 || len(envelope.Result) == 0 || json.Unmarshal(envelope.Result, out) != nil) {
		return nil, errResumeProvider
	}
	return headers, nil
}

func (m *resumeMCP) call(ctx context.Context, tool string, args, out any) error {
	cursor := ""
	for i := 0; i < 10; i++ {
		var list struct {
			Tools []struct{ Name string }
			Next  string `json:"nextCursor"`
		}
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if _, err := m.request(ctx, "tools/list", params, &list); err != nil {
			return err
		}
		for _, t := range list.Tools {
			if t.Name == tool {
				return m.callListed(ctx, tool, args, out)
			}
		}
		if list.Next == "" || list.Next == cursor {
			break
		}
		cursor = list.Next
	}
	return errResumeCapability
}

func (m *resumeMCP) callListed(ctx context.Context, tool string, args, out any) error {
	var result struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct{ Type, Text string }
	}
	if args == nil {
		args = map[string]any{}
	}
	_, err := m.request(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &result)
	if err != nil {
		return err
	}
	if result.IsError {
		return errors.New("resume_provider_tool_error")
	}
	if out == nil {
		return nil
	}
	data := result.Structured
	if len(data) == 0 && len(result.Content) == 1 && result.Content[0].Type == "text" {
		data = json.RawMessage(result.Content[0].Text)
	}
	if len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || json.Unmarshal(data, out) != nil {
		return errResumeProvider
	}
	return nil
}

type resumeRemoteIdentity struct {
	Subject string `json:"subject"`
	Label   string `json:"label"`
}

func (m *resumeMCP) identity(ctx context.Context) (resumeRemoteIdentity, error) {
	var id resumeRemoteIdentity
	if err := m.call(ctx, "account_identity", nil, &id); err != nil {
		return id, err
	}
	if strings.TrimSpace(id.Subject) == "" || strings.TrimSpace(id.Label) == "" || len(id.Subject) > 512 || len(id.Label) > 512 {
		return id, errResumeProvider
	}
	return id, nil
}
