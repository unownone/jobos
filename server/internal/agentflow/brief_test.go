package agentflow

import (
	"strings"
	"testing"
)

func TestOpeningBriefGroupsAndNamedRows(t *testing.T) {
	jobs := []BriefJob{
		{ID: "d", Status: "discovered", Company: "D", Title: "T"},
		{ID: "s", Status: "shortlisted", Company: "S", Title: "T"},
		{ID: "w", Status: "waiting", Company: "W", Title: "T"},
		{ID: "k", Status: "skipped", Company: "K", Title: "T"},
		{ID: "c", Status: "closed_withdrawn", Company: "C", Title: "T"},
		{ID: "stop", Status: "discovered", Stopped: true, Company: "P", Title: "T"},
		{ID: "chat-old", Status: "chatting", Company: "Old", Title: "Chat", UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "chat-new", Status: "chatting", Company: "New", Title: "Chat", UpdatedAt: "2026-06-01T00:00:00Z"},
		{ID: "block", Status: "apply_blocked", Company: "Block", Title: "Role", UpdatedAt: "2026-05-01T00:00:00Z", Blocker: "captcha"},
		{ID: "int", Status: "interview", Company: "Int", Title: "Role", UpdatedAt: "2026-04-01T00:00:00Z"},
		{ID: "off", Status: "offer", Company: "Off", Title: "Role", UpdatedAt: "2026-03-01T00:00:00Z"},
		{ID: "extra", Status: "chatting", Company: "Extra", Title: "Role", UpdatedAt: "2026-02-01T00:00:00Z"},
		{ID: "extra2", Status: "offer", Company: "Off2", Title: "Role", UpdatedAt: "2026-07-01T00:00:00Z"},
	}
	brief := BuildBrief(jobs, []RunningLoopLine{{Lane: "find", Status: "running"}})
	if brief.InMotion != 2 || brief.Waiting != 1 || brief.Passed != 1 || brief.Closed != 1 || brief.Paused != 1 {
		t.Fatalf("counts %#v", brief)
	}
	if brief.NeedsYou != 7 {
		t.Fatalf("needs you %d", brief.NeedsYou)
	}
	if len(brief.Rows) != 5 || brief.Omitted != 2 {
		t.Fatalf("rows %d omitted %d", len(brief.Rows), brief.Omitted)
	}
	want := []string{"extra2", "off", "int", "block", "chat-new"}
	for i, id := range want {
		if brief.Rows[i].JobID != id {
			t.Fatalf("row %d = %s, want %s", i, brief.Rows[i].JobID, id)
		}
	}
	if brief.Rows[3].Step != "Clear the blocker already written on the job" {
		t.Fatal(brief.Rows[3].Step)
	}
	if brief.RunningLine != "find is running." {
		t.Fatal(brief.RunningLine)
	}
	stoppedOffer := BuildBrief([]BriefJob{{ID: "x", Status: "offer", Stopped: true}}, nil)
	if stoppedOffer.NeedsYou != 0 || stoppedOffer.Paused != 1 || len(stoppedOffer.Rows) != 0 {
		t.Fatalf("stopped offer leaked %#v", stoppedOffer)
	}
}

func TestSpeakNudgeOrder(t *testing.T) {
	base := EndNudge(LaneFind, "done")
	top := &BriefRow{JobID: "j", Company: "Acme", Title: "Engineer", Status: "interview", Step: "Prep this round"}
	got := SpeakNudge(base, top, false, "", false)
	if len(got.Speak) != 2 || got.Speak[0] == got.Speak[1] {
		t.Fatalf("%#v", got.Speak)
	}
	if got.Speak[1] != base.Prompt {
		t.Fatalf("lane sentence %#v", got)
	}
	if !strings.Contains(got.Prompt, "Acme") || !strings.Contains(got.Prompt, "Prep this round") || !strings.Contains(got.Prompt, base.Prompt) {
		t.Fatal(got.Prompt)
	}
	blocked := SpeakNudge(base, top, true, "needs a browser", true)
	if len(blocked.Speak) != 1 || blocked.Blocker != "needs a browser" {
		t.Fatalf("%#v", blocked)
	}
	if !strings.Contains(blocked.Prompt, "Acme") || !strings.Contains(blocked.Prompt, "needs a browser") {
		t.Fatal(blocked.Prompt)
	}
	plain := SpeakNudge(base, nil, false, "", false)
	if plain.Prompt != base.Prompt || len(plain.Speak) != 1 {
		t.Fatalf("%#v", plain)
	}
}
