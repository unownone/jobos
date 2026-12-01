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
