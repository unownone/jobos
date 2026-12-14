package httpapi

import (
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBuildMCPClientSnippets(t *testing.T) {
	snippets := BuildMCPClientSnippets("https://ikr.one/")
	if len(snippets) < 4 {
		t.Fatalf("expected cursor/claude/grok/codex, got %d", len(snippets))
	}
	ids := map[string]bool{}
	for _, snip := range snippets {
		ids[snip.ID] = true
		if snip.Config == "" || snip.Label == "" {
			t.Fatalf("empty snippet %#v", snip)
		}
		if !strings.Contains(snip.Config, "https://ikr.one/mcp") {
			t.Fatalf("missing mcp url in %s: %s", snip.ID, snip.Config)
		}
		if strings.Contains(snip.Config, "jh_agt_") || strings.Contains(snip.Config, "Authorization") {
			t.Fatalf("snippet must be URL-only: %s", snip.Config)
		}
	}
	for _, want := range []string{"cursor", "claude", "grok", "codex"} {
		if !ids[want] {
			t.Fatalf("missing client %s", want)
		}
	}
	codex := snippets[3]
	if codex.Format != "toml" || !strings.Contains(codex.Config, "[mcp_servers.jobos]") {
		t.Fatalf("codex toml %#v", codex)
	}
}

func TestToolCatalogCoversParitySurface(t *testing.T) {
	tools := toolCatalog()
	names := map[string]bool{}
	for _, tool := range tools {
		name, _ := tool["name"].(string)
		names[name] = true
	}
	required := []string{
		"get_started", "list_jobs", "create_job", "update_job", "delete_job",
		"queue_push", "queue_claim", "queue_ack", "queue_nack", "queue_mine", "queue_list",
		"recall_memory", "write_memory", "delete_memory", "solidify_memory",
		"memory_pods", "patch_memory", "move_memory",
		"get_candidate", "candidate_status", "put_candidate", "get_resume", "put_resume",
		"list_skills", "get_skill", "create_skill", "patch_skill", "fork_skill",
		"list_mcps", "get_mcp",
		"list_recordings", "get_recording", "create_recording", "proctor_recording", "promote_recording", "decline_recording",
		"list_invites", "create_invite", "revoke_invite",
		"list_agents", "create_agent", "rotate_agent_key", "disable_agent",
		"list_people", "create_person", "list_events", "heartbeat",
		"list_presence", "get_presence",
		"create_message", "list_messages", "read_message",
		"hygiene", "vacuum", "import_jobs", "export_ledger",
		"skills_zip", "rebuild_pack", "seed_registry",
		"dashboard", "list_users",
		"add_token_burn", "list_token_burns", "token_burn_summary",
		"a2a_directory", "list_peers", "create_peer", "send_peer", "poll_events",
		"whoami", "meta", "onboarding",
		"identify", "route_ask", "start_loop", "next_loop", "end_loop",
	}
	for _, name := range required {
		if !names[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
}

func TestBoardSchemasInBothCatalogs(t *testing.T) {
	required := map[string][]string{
		"manage_board":  {"action", "name", "job_id", "q", "status", "tag", "stopped", "replace"},
		"list_job_tags": {"boards_only"},
		"list_jobs":     {"board", "lane", "status", "tag", "stopped", "q", "sort_tag"},
		"update_job":    {"dry_run", "rejection_by", "company_remarks", "user_remarks"},
		"create_person": {"job_id", "other_job_ids", "linkedin_url", "email", "do_not_contact", "notes"},
		"update_person": {"link_job_id", "unlink_job_id", "job_id", "other_job_ids", "linkedin_url", "do_not_contact"},
	}
	for _, profile := range []string{"", "board"} {
		catalog := map[string]gin.H{}
		for _, tool := range advertisedTools(profile) {
			catalog[tool["name"].(string)] = tool["inputSchema"].(gin.H)
		}
		for name, fields := range required {
			if catalog[name] == nil {
				t.Fatalf("catalog %q missing %s", profile, name)
			}
			props := catalog[name]["properties"].(gin.H)
			for _, field := range fields {
				if props[field] == nil {
					t.Errorf("catalog %q missing %s.%s", profile, name, field)
				}
			}
		}
	}
}
