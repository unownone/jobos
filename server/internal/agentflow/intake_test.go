package agentflow

import (
	"strings"
	"testing"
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

func TestIntakeResearchAsksForProof(t *testing.T) {
	got := IntakePrefix("research", "apply", sampleProfile, nil)
	if !strings.Contains(got, "what to prove") {
		t.Fatalf("%s", got)
	}
}
