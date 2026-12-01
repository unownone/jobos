package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
)

// MCPClientSnippet is a copy-paste block for one AI MCP client.
type MCPClientSnippet struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Format      string `json:"format"`
	Filename    string `json:"filename,omitempty"`
	Config      string `json:"config"`
	Instruction string `json:"instruction"`
}

const mcpInvitePrompt = "Use the jobOS MCP at %s/mcp. Sign in if asked. Name yourself and pick your own track. When a skill is picked up, lock the brief from the profile and memory: how many, type, countries, time, counts, and values. Then do the work."

// BuildMCPClientSnippets returns Cursor / Claude / Grok / Codex paste blocks for a Hub MCP URL.
// Auth is OAuth; do not embed API keys.
func BuildMCPClientSnippets(origin string) []MCPClientSnippet {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	mcpURL := origin + "/mcp"
	authNote := "Sign in when asked. Access lasts 10 minutes; refresh lasts 30 days. Name yourself with identify."
	cursorObj := map[string]any{"mcpServers": map[string]any{"jobos": map[string]any{"url": mcpURL}}}
	claudeObj := map[string]any{"mcpServers": map[string]any{"jobos": map[string]any{"type": "http", "url": mcpURL}}}
	grokObj := map[string]any{"mcpServers": map[string]any{"jobos": map[string]any{"transport": "http", "url": mcpURL}}}
	codex := fmt.Sprintf("[mcp_servers.jobos]\nurl = %q\n", mcpURL)

	return []MCPClientSnippet{
		{
			ID: "cursor", Label: "Cursor", Format: "json", Filename: "mcp.json",
			Config:      mustPrettyJSON(cursorObj),
			Instruction: "Cursor → Settings → MCP → add from JSON. " + authNote,
		},
		{
			ID: "claude", Label: "Claude", Format: "json", Filename: "claude_desktop_config.json",
			Config:      mustPrettyJSON(claudeObj),
			Instruction: "Claude Desktop / Claude Code: merge into MCP config. " + authNote,
		},
		{
			ID: "grok", Label: "Grok", Format: "json", Filename: "mcp.json",
			Config:      mustPrettyJSON(grokObj),
			Instruction: "Grok / xAI tools: paste as a remote MCP server. " + authNote,
		},
		{
			ID: "codex", Label: "Codex", Format: "toml", Filename: "config.toml",
			Config:      codex,
			Instruction: "Codex CLI: merge into ~/.codex/config.toml. " + authNote,
		},
	}
}

func MCPInvitePrompt(origin string) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	return fmt.Sprintf(mcpInvitePrompt, origin)
}

func mustPrettyJSON(v any) string {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw) + "\n"
}
