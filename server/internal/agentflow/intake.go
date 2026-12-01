package agentflow

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// IntakePrefix is the run brief prepended when a skill is picked up.
// The profile is the base. Memory overrides a field only when the agent can
// see that the memory names that field. The human's message and a steer win
// for this run.
func IntakePrefix(role, lane, profileYAML string, facts []RankedFact) string {
	profile := parseHuntProfile(profileYAML)
	focus, gather := briefFocus(role, lane)
	var b strings.Builder
	b.WriteString("# Run brief\n\n")
	b.WriteString("Be eager. This skill is picked up, so lock this brief before the first search, submit, or send. ")
	b.WriteString("The profile is the base. Memory overrides the profile when a memory line names the same field (a count, a type, a country, a time window, or a value); say that you used the memory. ")
	b.WriteString("The human's message and a steer win over both for this run. ")
	b.WriteString("Say the filled values back in one pass. Ask only for a change, or for a field under Still open. ")
	b.WriteString("Wait on an open field. A field they already named is locked. Then start.\n\n")
	b.WriteString("This skill can " + focus + ". Gather: " + gather + ".\n\n")
	if !profile.present {
		b.WriteString("Profile: not onboarded. Stop for /onboarding before you invent a candidate. Every field below is open.\n\n")
	}
	b.WriteString("## Base from the profile\n")
	laneCaps := countLane(role, lane)
	for _, line := range profile.lines(laneCaps) {
		b.WriteString("- " + line + "\n")
	}
	b.WriteString("\n## Base from memory\n")
	mem := memoryBriefLines(facts)
	if len(mem) == 0 {
		b.WriteString("- none yet\n")
	} else {
		for _, line := range mem {
			b.WriteString("- " + line + "\n")
		}
	}
	b.WriteString("\n## Still open\n")
	open := profile.openFields(laneCaps)
	if len(open) == 0 {
		b.WriteString("- none in the profile. Confirm the base in one sentence and start. Ask the time window only when memory and the human have not already set it.\n")
	} else {
		for _, line := range open {
			b.WriteString("- " + line + "\n")
		}
	}
	b.WriteString("\nFilled fields are the answer for this run. Ask and wait on Still open. Then do the skill.\n")
	return b.String()
}

func briefFocus(role, lane string) (can, gather string) {
	switch NormalizeLane(firstSet(role, lane)) {
	case LaneFind:
		return "find and shortlist", "how many to find and shortlist, what type, which countries, what time, the caps, and the values that veto a listing"
	case LaneApply:
		return "submit applications", "how many to submit, which types, which countries to keep, what time, the daily cap, and the values that veto a submit"
	case LaneOutreach:
		return "write to people", "how many people, which roles or companies, which countries, when to send, the touch cap, and who is in scope"
	}
	key := strings.ToLower(strings.TrimSpace(role))
	switch key {
	case "research":
		return "research a company, posting, or person", "what to prove, which company or role, how deep, the time box, and countries when the search is for people"
	case "maintain", "maintenance", "catalog":
		return "keep skills, MCPs, and the board true", "what to refresh, how many registries, and what is stale. Use the hunt brief only to match tools to this candidate. Leave search, submit, and send to the other lanes"
	default:
		return "do this work", "how many, what type, which countries, what time, the counts, and the values"
	}
}

func firstSet(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// countLane is the hunt lane whose caps can close "how many" and "counts".
// A cap from another lane stays visible in the counts line and does not close those fields.
func countLane(role, lane string) string {
	if name := NormalizeLane(role); name != "" {
		return name
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "research", "maintain", "maintenance", "catalog":
		return ""
	}
	return NormalizeLane(lane)
}

type huntProfile struct {
	present   bool
	titles    []string
	seniority []string
	domains   []string
	locations []string
	home      string
	remote    string
	salary    string
	sizes     []string
	must      []string
	deals     []string
	workAuth  string
	visa      string
	timezone  string
	discovers int
	shortlist int
	applies   int
	touches   int
	easyApply string
}

func (p huntProfile) lines(lane string) []string {
	return []string{
		"how many: " + p.howMany(lane),
		"type: " + p.typeLine(),
		"countries: " + p.countryLine(),
		"time: " + p.timeLine(),
		"counts: " + p.countLine(),
		"values: " + p.valueLine(),
	}
}

func (p huntProfile) howMany(lane string) string {
	switch NormalizeLane(lane) {
	case LaneFind:
		var parts []string
		if p.discovers > 0 {
			parts = append(parts, fmt.Sprintf("up to %d found per cycle", p.discovers))
		}
		if p.shortlist > 0 {
			parts = append(parts, fmt.Sprintf("up to %d shortlisted per cycle", p.shortlist))
		}
		if len(parts) == 0 {
			return "not set"
		}
		return strings.Join(parts, "; ")
	case LaneApply:
		if p.applies == 0 {
			return "not set"
		}
		return fmt.Sprintf("up to %d applies today", p.applies)
	case LaneOutreach:
		if p.touches == 0 {
			return "not set"
		}
		return fmt.Sprintf("up to %d touches per person", p.touches)
	default:
		return "not set"
	}
}

func (p huntProfile) laneCapsSet(lane string) bool {
	switch NormalizeLane(lane) {
	case LaneFind:
		return p.shortlist > 0 || p.discovers > 0
	case LaneApply:
		return p.applies > 0
	case LaneOutreach:
		return p.touches > 0
	default:
		return false
	}
}

func (p huntProfile) typeLine() string {
	if len(p.titles) == 0 && len(p.seniority) == 0 && len(p.domains) == 0 {
		return "not set"
	}
	return joinLabeled("titles", p.titles) + "; " + joinLabeled("seniority", p.seniority) + "; " + joinLabeled("domains", p.domains)
}

func (p huntProfile) countryLine() string {
	if len(p.locations) == 0 {
		if p.home == "" {
			return "not set"
		}
		return "not set (home is " + p.home + "; home is not a search country until they say so)"
	}
	line := strings.Join(p.locations, ", ")
	if p.home != "" {
		line += "; home: " + p.home
	}
	return line
}

func (p huntProfile) timeLine() string {
	zone := p.timezone
	if zone == "" {
		zone = "not set"
	}
	return "timezone " + zone + "; window: not in the profile"
}

func (p huntProfile) countLine() string {
	if p.discovers == 0 && p.shortlist == 0 && p.applies == 0 && p.touches == 0 && p.easyApply == "" {
		return "not set"
	}
	line := fmt.Sprintf("discovers %d / cycle, shortlist %d / cycle, applies %d / day, outreach %d / person", p.discovers, p.shortlist, p.applies, p.touches)
	if p.easyApply != "" {
		line += "; easy apply: " + p.easyApply
	}
	return line
}

func (p huntProfile) valueLine() string {
	if len(p.must) == 0 && len(p.deals) == 0 && p.remote == "" && p.salary == "" && len(p.sizes) == 0 && p.workAuth == "" && p.visa == "" {
		return "not set"
	}
	parts := []string{
		joinLabeled("must-haves", p.must),
		joinLabeled("deal-breakers", p.deals),
	}
	if p.remote != "" {
		parts = append(parts, "remote: "+p.remote)
	}
	if len(p.sizes) > 0 {
		parts = append(parts, "company size: "+strings.Join(p.sizes, ", "))
	}
	if p.salary != "" {
		parts = append(parts, "salary floor USD: "+p.salary)
	}
	if p.workAuth != "" {
		parts = append(parts, "work authorization: "+p.workAuth)
	}
	if p.visa != "" {
		parts = append(parts, "visa needs: "+p.visa)
	}
	return strings.Join(parts, "; ")
}

func (p huntProfile) openFields(lane string) []string {
	if !p.present {
		return []string{
			"how many",
			"type (titles, seniority, domains)",
			"countries",
			"time (timezone and the window for this run)",
			"counts",
			"values (must-haves, deal-breakers, remote, company size, salary)",
		}
	}
	var open []string
	if !p.laneCapsSet(lane) {
		open = append(open, "how many")
	}
	if len(p.titles) == 0 && len(p.seniority) == 0 && len(p.domains) == 0 {
		open = append(open, "type (titles, seniority, domains)")
	}
	if len(p.locations) == 0 {
		open = append(open, "countries")
	}
	open = append(open, "time window for this run, unless memory or the human already named one (timezone is "+emptyAs(p.timezone, "not set")+")")
	if !p.laneCapsSet(lane) {
		open = append(open, "counts")
	}
	if len(p.must) == 0 && len(p.deals) == 0 {
		open = append(open, "values (must-haves and deal-breakers)")
	}
	return open
}

func emptyAs(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func joinLabeled(label string, items []string) string {
	if len(items) == 0 {
		return label + ": not set"
	}
	return label + ": " + strings.Join(items, ", ")
}

func memoryBriefLines(facts []RankedFact) []string {
	var lines []string
	for _, fact := range facts {
		if len(lines) == 5 {
			break
		}
		title := strings.TrimSpace(fact.Title)
		if title == "" {
			title = strings.TrimSpace(fact.Kind)
		}
		body := clipText(fact.Body, 160)
		if title == "" && body == "" {
			continue
		}
		if body == "" {
			lines = append(lines, title)
			continue
		}
		if title == "" {
			lines = append(lines, body)
			continue
		}
		lines = append(lines, title+": "+body)
	}
	return lines
}

func clipText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if n < 4 || len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

type profileYAML struct {
	Titles    []string `yaml:"titles"`
	Locations []string `yaml:"locations"`
	Timezone  string   `yaml:"timezone"`
	Identity  struct {
		Location          string `yaml:"location"`
		Timezone          string `yaml:"timezone"`
		WorkAuthorization string `yaml:"work_authorization"`
	} `yaml:"identity"`
	Target struct {
		Titles       []string `yaml:"titles"`
		Seniority    []string `yaml:"seniority"`
		Domains      []string `yaml:"domains"`
		Locations    []string `yaml:"locations"`
		Remote       string   `yaml:"remote"`
		SalaryFloor  int      `yaml:"salary_floor_usd"`
		VisaNeeds    *bool    `yaml:"visa_needs"`
		CompanySizes []string `yaml:"company_sizes"`
		MustHaves    []string `yaml:"must_haves"`
		DealBreakers []string `yaml:"deal_breakers"`
	} `yaml:"target"`
	Constraints struct {
		MaxDiscovers int    `yaml:"max_discovers_per_cycle"`
		MaxShortlist int    `yaml:"max_shortlist_per_cycle"`
		MaxApplies   int    `yaml:"max_applies_per_day"`
		MaxTouches   int    `yaml:"max_outreach_touches_per_person"`
		EasyApply    string `yaml:"easy_apply_policy"`
	} `yaml:"constraints"`
}

func parseHuntProfile(text string) huntProfile {
	text = strings.TrimSpace(text)
	if text == "" {
		return huntProfile{}
	}
	var doc profileYAML
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return huntProfile{present: true}
	}
	p := huntProfile{present: true}
	p.titles = firstList(doc.Target.Titles, doc.Titles)
	p.seniority = cleanList(doc.Target.Seniority)
	p.domains = cleanList(doc.Target.Domains)
	p.locations = firstList(doc.Target.Locations, doc.Locations)
	p.home = strings.TrimSpace(doc.Identity.Location)
	p.remote = strings.TrimSpace(doc.Target.Remote)
	if doc.Target.SalaryFloor > 0 {
		p.salary = fmt.Sprintf("%d", doc.Target.SalaryFloor)
	}
	p.sizes = cleanList(doc.Target.CompanySizes)
	p.must = cleanList(doc.Target.MustHaves)
	p.deals = cleanList(doc.Target.DealBreakers)
	p.workAuth = strings.TrimSpace(doc.Identity.WorkAuthorization)
	if doc.Target.VisaNeeds != nil {
		if *doc.Target.VisaNeeds {
			p.visa = "yes"
		} else {
			p.visa = "no"
		}
	}
	p.timezone = strings.TrimSpace(doc.Identity.Timezone)
	if p.timezone == "" {
		p.timezone = strings.TrimSpace(doc.Timezone)
	}
	p.discovers = doc.Constraints.MaxDiscovers
	p.shortlist = doc.Constraints.MaxShortlist
	p.applies = doc.Constraints.MaxApplies
	p.touches = doc.Constraints.MaxTouches
	p.easyApply = strings.TrimSpace(doc.Constraints.EasyApply)
	return p
}

func firstList(primary, fallback []string) []string {
	if cleaned := cleanList(primary); len(cleaned) > 0 {
		return cleaned
	}
	return cleanList(fallback)
}

func cleanList(items []string) []string {
	var out []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}
