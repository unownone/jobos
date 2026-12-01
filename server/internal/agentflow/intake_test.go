package agentflow

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const sampleProfile = `
identity:
  location: "Bengaluru, India"
  timezone: "Asia/Kolkata"
  work_authorization: "India citizen"
target:
  titles: ["Staff Software Engineer"]
  seniority: ["staff"]
  domains: ["infra"]
  locations: ["Remote", "Bengaluru"]
  remote: "required-or-hybrid"
  must_haves: ["Writes production code"]
  deal_breakers: ["Unpaid trials"]
constraints:
  max_shortlist_per_cycle: 12
  max_applies_per_day: 8
  max_outreach_touches_per_person: 2
`

func TestIntakeUsesProfileAsBase(t *testing.T) {
	got := IntakePrefix("apply", "", sampleProfile, []RankedFact{{
		MemoryFact: MemoryFact{Title: "Countries", Body: "India only this month", Kind: "preference"},
	}})
	for _, want := range []string{
		"Be eager",
		"The profile is the base",
		"Staff Software Engineer",
		"Remote, Bengaluru",
		"up to 8 applies today",
		"Writes production code",
		"Asia/Kolkata",
		"Countries: India only this month",
		"time window for this run",
		"Memory overrides",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "how many\n") && strings.Contains(got, "- how many\n") {
		t.Fatal("how many is filled by the cap and should not be open")
	}
}

func TestIntakeFlatProfileAndEmptyMemory(t *testing.T) {
	got := IntakePrefix("discovery", "", "titles:\n  - Engineer\nlocations:\n  - Remote\n", nil)
	if !strings.Contains(got, "titles: Engineer") || !strings.Contains(got, "countries: Remote") {
		t.Fatalf("%s", got)
	}
	if !strings.Contains(got, "- none yet") {
		t.Fatalf("memory %s", got)
	}
	if !strings.Contains(got, "find and shortlist") {
		t.Fatalf("focus %s", got)
	}
	if !strings.Contains(got, "- how many") || !strings.Contains(got, "- counts") {
		t.Fatalf("open %s", got)
	}
}

func TestIntakeMissingProfileStaysOpen(t *testing.T) {
	got := IntakePrefix("maintain", "", "  ", nil)
	if !strings.Contains(got, "not onboarded") || !strings.Contains(got, "- countries") {
		t.Fatalf("%s", got)
	}
	if !strings.Contains(got, "Leave search, submit, and send") {
		t.Fatalf("maintain focus %s", got)
	}
}

func TestIntakeOtherLaneCapStaysOpen(t *testing.T) {
	profile := "target:\n  titles: [Engineer]\n  locations: [India]\nconstraints:\n  max_applies_per_day: 8\n"
	got := IntakePrefix("discovery", "", profile, nil)
	if !strings.Contains(got, "how many: not set") || !strings.Contains(got, "- how many\n") || !strings.Contains(got, "- counts\n") {
		t.Fatalf("find should ask for its own cap\n%s", got)
	}
	apply := IntakePrefix("apply", "", profile, nil)
	if strings.Contains(apply, "how many: not set") || strings.Contains(apply, "- how many\n") || strings.Contains(apply, "- counts\n") {
		t.Fatalf("apply cap should close apply\n%s", apply)
	}
	outreach := IntakePrefix("outreach", "", "constraints:\n  max_shortlist_per_cycle: 12\ntarget:\n  titles: [Engineer]\n  locations: [India]\n", nil)
	if !strings.Contains(outreach, "how many: not set") || !strings.Contains(outreach, "- counts\n") {
		t.Fatalf("shortlist cap should not close outreach\n%s", outreach)
	}
}

func TestIntakeResearchAsksForProof(t *testing.T) {
	got := IntakePrefix("research", "apply", sampleProfile, nil)
	if !strings.Contains(got, "what to prove") {
		t.Fatalf("%s", got)
	}
}

func TestIntakeReadsEditorProfile(t *testing.T) {
	// Exact shape from web/src/profile.ts toYaml: flat scalars, comma-separated lists.
	profile := "" +
		"name: Ada Lovelace\n" +
		"email: ada@lovelace.test\n" +
		"location: Bengaluru, India\n" +
		"timezone: Asia/Kolkata\n" +
		"work_authorization: India citizen\n" +
		"titles: Staff Engineer, Senior Backend\n" +
		"locations: Remote, Bengaluru\n" +
		"seniority: staff\n" +
		"domains: infra, developer tools\n" +
		"remote: required-or-hybrid\n" +
		"must_haves: Ownership of a system, not ticket farming\n" +
		"deal_breakers: Unpaid trials\n"
	got := IntakePrefix("discovery", "", profile, nil)
	for _, want := range []string{
		"Staff Engineer, Senior Backend",
		"Remote, Bengaluru",
		"seniority: staff",
		"domains: infra, developer tools",
		"remote: required-or-hybrid",
		"Ownership of a system, not ticket farming",
		"Unpaid trials",
		"work authorization: India citizen",
		"home: Bengaluru, India",
		"Asia/Kolkata",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "not onboarded") {
		t.Fatalf("editor profile was dropped\n%s", got)
	}
}

func TestIntakeAbsentCapIsNotZero(t *testing.T) {
	profile := "constraints:\n  max_shortlist_per_cycle: 12\n  max_applies_per_day: 0\ntarget:\n  titles: [Engineer]\n  locations: [India]\n"
	got := IntakePrefix("discovery", "", profile, nil)
	if !strings.Contains(got, "shortlist 12 / cycle") || !strings.Contains(got, "applies 0 / day") {
		t.Fatalf("explicit numbers\n%s", got)
	}
	if !strings.Contains(got, "discovers: not set") || !strings.Contains(got, "outreach: not set") {
		t.Fatalf("absent caps\n%s", got)
	}
	if strings.Contains(got, "discovers 0") || strings.Contains(got, "outreach 0") {
		t.Fatalf("absent cap rendered as zero\n%s", got)
	}
	apply := IntakePrefix("apply", "", profile, nil)
	if strings.Contains(apply, "how many: not set") || strings.Contains(apply, "- how many\n") {
		t.Fatalf("explicit zero is the apply count\n%s", apply)
	}
}

func TestIntakeClipsOnRuneBoundary(t *testing.T) {
	body := strings.Repeat("a", 156) + "ééx"
	got := clipText(body, 160)
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "...") || strings.Contains(got, "é") {
		t.Fatalf("%q", got)
	}
	if clipText("short", 160) != "short" {
		t.Fatal(clipText("short", 160))
	}
}

func TestIntakeMarksHiddenMemory(t *testing.T) {
	var facts []RankedFact
	for i := 0; i < 6; i++ {
		facts = append(facts, RankedFact{MemoryFact: MemoryFact{Title: "Fact", Body: string(rune('a' + i))}})
	}
	lines := memoryBriefLines(facts)
	if len(lines) != 6 || !strings.Contains(lines[5], "1 more memory facts") {
		t.Fatalf("%#v", lines)
	}
	got := FormatIntake("apply", "", sampleProfile, nil, IntakeFlags{ProfileUnavailable: true, MemoryUnavailable: true})
	if strings.Contains(got, "not onboarded") || strings.Contains(got, "- none yet") {
		t.Fatalf("%s", got)
	}
	if !strings.Contains(got, "unreadable right now") || !strings.Contains(got, "unavailable") {
		t.Fatalf("%s", got)
	}
}
