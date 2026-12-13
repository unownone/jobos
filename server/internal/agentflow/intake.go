package agentflow

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// IntakeFlags tells the brief when a read failed, so a storage error is not
// treated as an empty profile or an empty memory.
type IntakeFlags struct {
	ProfileUnavailable bool
	MemoryUnavailable  bool
}

// IntakePrefix is the run brief prepended when a skill is picked up.
// The profile is the base. Memory overrides a field only when the agent can
// see that the memory names that field. The human's message and a steer win
// for this run.
func IntakePrefix(role, lane, profileYAML string, facts []RankedFact) string {
	return FormatIntake(role, lane, profileYAML, facts, IntakeFlags{})
}

// FormatIntake is IntakePrefix plus read-failure flags.
func FormatIntake(role, lane, profileYAML string, facts []RankedFact, flags IntakeFlags) string {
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
	if flags.ProfileUnavailable {
		b.WriteString("Profile: unreadable right now. Retry the profile read before you lock this brief. This is not a missing profile, so do not send the human to /onboarding for this error.\n\n")
	} else if !profile.present {
		b.WriteString("Profile: not onboarded. Stop for /onboarding before you invent a candidate. Every field below is open.\n\n")
	}
	b.WriteString("## Base from the profile\n")
	laneCaps := countLane(role, lane)
	for _, line := range profile.lines(laneCaps) {
		b.WriteString("- " + line + "\n")
	}
	b.WriteString("\n## Base from memory\n")
	if flags.MemoryUnavailable {
		b.WriteString("- unavailable. Call recall_memory and retry before you lock a field. Do not treat this as an empty memory.\n")
	} else {
		mem := memoryBriefLines(facts)
		if len(mem) == 0 {
			b.WriteString("- none yet\n")
		} else {
			for _, line := range mem {
				b.WriteString("- " + line + "\n")
			}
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
	discovers optionalInt
	shortlist optionalInt
	applies   optionalInt
	touches   optionalInt
	easyApply string
	window    string
}

type optionalInt struct {
	set bool
	n   int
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
		if p.discovers.set {
			parts = append(parts, fmt.Sprintf("up to %d found per cycle", p.discovers.n))
		}
		if p.shortlist.set {
			parts = append(parts, fmt.Sprintf("up to %d shortlisted per cycle", p.shortlist.n))
		}
		if len(parts) == 0 {
			return "not set"
		}
		return strings.Join(parts, "; ")
	case LaneApply:
		if !p.applies.set {
			return "not set"
		}
		return fmt.Sprintf("up to %d applies today", p.applies.n)
	case LaneOutreach:
		if !p.touches.set {
			return "not set"
		}
		return fmt.Sprintf("up to %d touches per person", p.touches.n)
	default:
		return "not set"
	}
}

func (p huntProfile) laneCapsSet(lane string) bool {
	switch NormalizeLane(lane) {
	case LaneFind:
		return p.shortlist.set || p.discovers.set
	case LaneApply:
		return p.applies.set
	case LaneOutreach:
		return p.touches.set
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
	window := p.window
	if window == "" {
		window = "not in the profile"
	}
	return "timezone " + zone + "; window: " + window
}

func (p huntProfile) countLine() string {
	if !p.discovers.set && !p.shortlist.set && !p.applies.set && !p.touches.set && p.easyApply == "" {
		return "not set"
	}
	line := strings.Join([]string{
		capPhrase("discovers", "/ cycle", p.discovers),
		capPhrase("shortlist", "/ cycle", p.shortlist),
		capPhrase("applies", "/ day", p.applies),
		capPhrase("outreach", "/ person", p.touches),
	}, ", ")
	if p.easyApply != "" {
		line += "; easy apply: " + p.easyApply
	}
	return line
}

func capPhrase(name, unit string, value optionalInt) string {
	if !value.set {
		return name + ": not set"
	}
	return fmt.Sprintf("%s %d %s", name, value.n, unit)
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
	if p.window == "" {
		open = append(open, "time window for this run, unless memory or the human already named one (timezone is "+emptyAs(p.timezone, "not set")+")")
	}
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
	for i, fact := range facts {
		if len(lines) == 5 {
			lines = append(lines, fmt.Sprintf("%d more memory facts. Call recall_memory before you lock a field those facts might override.", len(facts)-i))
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
	cut := n - 3
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func parseHuntProfile(text string) huntProfile {
	text = strings.TrimSpace(text)
	if text == "" {
		return huntProfile{}
	}
	var root map[string]any
	if err := yaml.Unmarshal([]byte(text), &root); err != nil || root == nil {
		return huntProfile{present: true}
	}
	p := huntProfile{present: true}
	p.titles = stringList(prefer(root, "target", "titles"), true)
	p.seniority = stringList(prefer(root, "target", "seniority"), true)
	p.domains = stringList(prefer(root, "target", "domains"), true)
	p.locations = stringList(prefer(root, "target", "locations"), true)
	p.home = scalar(prefer(root, "identity", "location"))
	p.remote = scalar(prefer(root, "target", "remote"))
	if salary, ok := wholeNumber(prefer(root, "target", "salary_floor_usd")); ok && salary > 0 {
		p.salary = strconv.Itoa(salary)
	}
	p.sizes = stringList(prefer(root, "target", "company_sizes"), true)
	p.must = stringList(prefer(root, "target", "must_haves"), false)
	p.deals = stringList(prefer(root, "target", "deal_breakers"), false)
	p.workAuth = scalar(prefer(root, "identity", "work_authorization"))
	if visa, ok := rootBool(prefer(root, "target", "visa_needs")); ok {
		if visa {
			p.visa = "yes"
		} else {
			p.visa = "no"
		}
	}
	p.timezone = scalar(prefer(root, "identity", "timezone"))
	p.window = scalar(prefer(root, "constraints", "search_window"))
	p.discovers = readCap(root, "max_discovers_per_cycle")
	p.shortlist = readCap(root, "max_shortlist_per_cycle")
	p.applies = readCap(root, "max_applies_per_day")
	p.touches = readCap(root, "max_outreach_touches_per_person")
	p.easyApply = scalar(prefer(root, "constraints", "easy_apply_policy"))
	return p
}

func prefer(root map[string]any, nest, key string) any {
	if nested, ok := root[nest].(map[string]any); ok {
		if value, ok := nested[key]; ok && !blank(value) {
			return value
		}
	}
	if value, ok := root[key]; ok && !blank(value) {
		return value
	}
	return nil
}

func readCap(root map[string]any, key string) optionalInt {
	value := prefer(root, "constraints", key)
	if value == nil {
		return optionalInt{}
	}
	n, ok := wholeNumber(value)
	if !ok {
		return optionalInt{}
	}
	return optionalInt{set: true, n: n}
}

func wholeNumber(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case uint64:
		return int(typed), true
	case float64:
		return int(typed), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

func rootBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "yes":
			return true, true
		case "false", "no":
			return false, true
		}
	}
	return false, false
}

func stringList(value any, splitCommas bool) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		if splitCommas {
			return splitList(typed)
		}
		text := strings.TrimSpace(typed)
		if text == "" {
			return nil
		}
		return []string{text}
	case []any:
		var out []string
		for _, item := range typed {
			text := scalar(item)
			if text != "" {
				out = append(out, text)
			}
		}
		return out
	default:
		text := scalar(value)
		if text == "" {
			return nil
		}
		if splitCommas {
			return splitList(text)
		}
		return []string{text}
	}
}

func splitList(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func scalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "yes"
		}
		return "no"
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func blank(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	default:
		return false
	}
}
