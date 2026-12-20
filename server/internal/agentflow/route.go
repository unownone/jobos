package agentflow

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const (
	askWhichLoop = "Which loop should I run: find jobs, apply, or outreach?"
	nearWindow   = 40
	useSkillCap  = 2
)

// AskDecision is the server's classification of one human message.
type AskDecision struct {
	Intent      string    `json:"intent,omitempty"`
	Lane        string    `json:"lane"`
	EnterLoop   bool      `json:"enter_loop"`
	AskUser     bool      `json:"ask_user"`
	Specific    bool      `json:"specific"`
	Question    string    `json:"question,omitempty"`
	SkillsNow   []string  `json:"skills_now"`
	SkillsLater []string  `json:"skills_later"`
	MCPs        []MCPNeed `json:"mcps"`
	Instruction string    `json:"instruction"`
}

// MCPNeed is an external MCP the lane may have to ask the human to connect.
type MCPNeed struct {
	Slug     string `json:"slug"`
	When     string `json:"when"`
	Required bool   `json:"required"`
	Ask      string `json:"ask"`
}

// Adoption is what the agent may load on this tick of a loop.
type Adoption struct {
	SkillsNow   []string  `json:"skills_now"`
	SkillsLater []string  `json:"skills_later"`
	MCPs        []MCPNeed `json:"mcps"`
	Instruction string    `json:"instruction"`
}

// LoopNudge is the end-of-loop hint. The agent shows it and waits.
type LoopNudge struct {
	Lane        string `json:"lane"`
	Prompt      string `json:"prompt"`
	Instruction string `json:"instruction"`
}

// UseCandidate is a registry skill or a pending recording considered for a nudge.
type UseCandidate struct {
	ID       string
	Slug     string
	Name     string
	Platform string
	Tags     string
	Body     string
	SkillID  string
	Status   string
	Origin   string
}

// UseSkill is one capped nudge returned to the agent.
type UseSkill struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Slug   string `json:"slug,omitempty"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
	Origin string `json:"origin,omitempty"`
}

var (
	boardWrite  = regexp.MustCompile(`\b(?:create|make|save|edit|update|pin|unpin|add|remove)\b.{0,80}\bboards?\b|\b(?:pin|unpin)\b.{0,40}\bjob\b`)
	contactCmd  = regexp.MustCompile(`\b(?:link|unlink|add|edit|create|update|list|show|read|get)\b.{0,60}\b(?:people|person|contacts?)\b`)
	boardRead   = regexp.MustCompile(`\b(?:show|list|read|fetch|open|get)\b.{0,80}\bboards?\b`)
	specificCmd = regexp.MustCompile(`\b(?:update|patch|delete|pause|resume|stop|show|list|read|export|import)\b.{0,40}\b(?:jobs?|skills?|mcp|memory|candidate|resume|invites?)\b`)
	specificGet = regexp.MustCompile(`\bget\s+(?:jobs?|skills?|mcp|resume|candidate)\b`)
	negWord     = regexp.MustCompile(`\b(?:don t|dont|do not|never|stop)\b`)
	cmdVerb     = regexp.MustCompile(`\b(?:update|patch|delete|pause|resume|stop|show|list|read|export|import|get)\b`)

	findVerb   = regexp.MustCompile(`\b(?:search for|look for|looking for|discover|shortlist|source|find)\b`)
	findNoun   = regexp.MustCompile(`\b(?:jobs?|roles?|work|openings?|positions?)\b`)
	findMe     = regexp.MustCompile(`\bfind me\b`)
	applyRe    = regexp.MustCompile(`\b(?:easy apply|applying|applications|application|apply)\b`)
	outreachRe = regexp.MustCompile(`\b(?:outreach|reach out|hiring managers?|recruiters?|linkedin dm|cold email|follow up)\b`)
	emailWord  = regexp.MustCompile(`\bemail\b`)
	emailNoun  = regexp.MustCompile(`\b(?:hiring|recruiters?|managers?|resume)\b`)

	genericPhrase = regexp.MustCompile(`\b(?:get started|help me get a job|i need a job|job hunt|start hunting)\b`)
	genericWord   = regexp.MustCompile(`\b(?:jobs?|roles?|career|hiring|openings?)\b`)

	preambles = []string{
		"i want to",
		"could you",
		"can you",
		"i wanna",
		"let s",
		"lets",
		"please",
		"hello",
		"hey",
		"hi",
	}
)

// RouteAsk classifies a human message. The server decides the loop.
var (
	boardRequest   = regexp.MustCompile(`\bboards?\b`)
	boardAdminVerb = regexp.MustCompile(`\b(create|make|assign|move|pin|organize|split|add|set up)\b`)
	boardReadVerb  = regexp.MustCompile(`\b(list|read|show|get|view|count|what)\b`)
	prohibit       = regexp.MustCompile(`\b(no|never|don t|dont|do not|without) (any )?(applications?|applying|apply|outreach|send|submit|reach out)\b`)
)

func specificIntent(intent, instruction string) AskDecision {
	return AskDecision{Intent: intent, Specific: intent != "blocked", Instruction: intent + ": " + instruction}
}

func RouteAsk(text string) AskDecision {
	norm := stripLeading(normalizeAsk(text))
	if boardRequest.MatchString(norm) {
		if negWord.MatchString(norm) || strings.HasPrefix(norm, "no ") {
			return specificIntent("blocked", "Clarify the requested board operation.")
		}
		if boardAdminVerb.MatchString(norm) {
			return specificIntent("board_admin", "Use manage_board or native bulk board tools only. Preview assignments first.")
		}
		if boardReadVerb.MatchString(norm) {
			return specificIntent("board_read", "Read only. Use list_boards or list_job_tags with boards_only=true and list_jobs with board_id.")
		}
	}
	if prohibit.MatchString(norm) || strings.Contains(norm, "discovery only") || strings.Contains(norm, "apply ready") {
		if findVerb.MatchString(norm) || strings.Contains(norm, "discovery only") {
			return enterDecision(LaneFind)
		}
		if strings.Contains(norm, "apply ready") && boardReadVerb.MatchString(norm) && !prohibit.MatchString(norm) {
			return specificIntent("job_read", "Read only. Use list_jobs with status apply_ready.")
		}
		if !strings.HasPrefix(norm, "apply to ") || prohibit.MatchString(norm) {
			return specificIntent("blocked", "No execution permitted. Clarify the requested operation.")
		}
	}
	if isGreeting(norm) {
		return askDecision()
	}
	if resumePreparation.MatchString(norm) {
		if negWord.MatchString(norm) || strings.HasPrefix(norm, "no ") {
			return specificIntent("blocked", "The human forbade résumé preparation. Do not call résumé tools.")
		}
		return specificIntent("resume_prepare", "Prepare a private résumé variant only for the explicitly selected job. Use resume_source to confirm the candidate's source and consent, then resume_variant. This is a specific action; do not start an apply loop or submit anything.")
	}
	if forbidden, specific := classifySpecific(norm); forbidden || specific {
		if forbidden {
			return AskDecision{
				SkillsNow:   []string{},
				SkillsLater: []string{},
				MCPs:        []MCPNeed{},
				Instruction: "The human forbade the action. The agent must not call the tool.",
			}
		}
		if boardWrite.MatchString(norm) {
			return AskDecision{Specific: true, SkillsNow: []string{}, SkillsLater: []string{}, MCPs: []MCPNeed{}, Instruction: "Use manage_board to save board rules, pin or unpin a job. Check list_job_tags with boards_only=true first. Do not start a loop."}
		}
		if contactCmd.MatchString(norm) {
			return AskDecision{Specific: true, SkillsNow: []string{}, SkillsLater: []string{}, MCPs: []MCPNeed{}, Instruction: "Use list_people, get_person, create_person or update_person for contact records and job links. Do not send a message. Do not start a loop."}
		}
		if boardRead.MatchString(norm) {
			return AskDecision{Specific: true, SkillsNow: []string{}, SkillsLater: []string{}, MCPs: []MCPNeed{}, Instruction: "Use list_job_tags with boards_only=true, then list_jobs with the exact board name for its jobs. Do not start a loop."}
		}
		return AskDecision{
			Specific:    true,
			SkillsNow:   []string{},
			SkillsLater: []string{},
			MCPs:        []MCPNeed{},
			Instruction: "This is a specific tool command. Use the matching tool. Do not start a loop.",
		}
	}
	if lane, ok := firstLane(norm); ok {
		return enterDecision(lane)
	}
	if genericPhrase.MatchString(norm) || genericWord.MatchString(norm) {
		return enterDecision(LaneFind)
	}
	return askDecision()
}

var resumePreparation = regexp.MustCompile(`\b(?:tailor|customi[sz]e|adapt|revise|prepare)\b.{0,80}(?:resume|résumé|cv)|(?:resume|résumé|cv).{0,80}\b(?:tailor|customi[sz]e|adapt|revise)\b`)

// classifySpecific reports whether a tool command is present.
// A negation that scopes over every match (don't, dont, do not, never, stop, or a leading no)
// is a denial, not an instruction to call the tool.
func classifySpecific(text string) (forbidden, specific bool) {
	var spans [][]int
	for _, re := range []*regexp.Regexp{specificCmd, specificGet, boardRead, boardWrite, contactCmd} {
		spans = append(spans, re.FindAllStringIndex(text, -1)...)
	}
	if len(spans) == 0 {
		return false, false
	}
	leadingNo := text == "no" || strings.HasPrefix(text, "no ")
	for _, span := range spans {
		at := span[0]
		if leadingNo || negationScopes(text, at) || stopNegatesCommand(text, at, span[1]) {
			forbidden = true
			continue
		}
		specific = true
	}
	if specific {
		return false, true
	}
	return forbidden, false
}

func negationScopes(text string, verbAt int) bool {
	from := verbAt - nearWindow
	if from < 0 {
		from = 0
	}
	segment := text[from:verbAt]
	cut := 0
	for _, br := range []string{" then ", " but "} {
		if i := strings.LastIndex(segment, br); i >= 0 && i+len(br) > cut {
			cut = i + len(br)
		}
	}
	return negWord.MatchString(segment[cut:])
}

// stopNegatesCommand is true when this match's verb is "stop" and a later command
// verb sits in the same match. "stop job" stays a command. "stop delete job" does not.
func stopNegatesCommand(text string, verbAt, end int) bool {
	if !strings.HasPrefix(text[verbAt:], "stop") {
		return false
	}
	rest := text[verbAt+len("stop") : end]
	for i, word := range strings.Fields(rest) {
		if i >= 4 {
			break
		}
		if word != "stop" && cmdVerb.MatchString(word) {
			return true
		}
	}
	return false
}

func askDecision() AskDecision {
	return AskDecision{
		AskUser:     true,
		Question:    askWhichLoop,
		SkillsNow:   []string{},
		SkillsLater: []string{},
		MCPs:        []MCPNeed{},
		Instruction: "Ask the human and wait. Do not start a loop.",
	}
}

func enterDecision(lane string) AskDecision {
	ad := AdoptionFor(ShippedRecipe(lane))
	return AskDecision{
		Lane:        lane,
		EnterLoop:   true,
		SkillsNow:   ad.SkillsNow,
		SkillsLater: ad.SkillsLater,
		MCPs:        ad.MCPs,
		Instruction: enterInstruction(lane, ad),
	}
}

func enterInstruction(lane string, ad Adoption) string {
	now := "the lane skill"
	if len(ad.SkillsNow) > 0 {
		now = ad.SkillsNow[0]
	}
	later := "none"
	if len(ad.SkillsLater) > 0 {
		later = strings.Join(ad.SkillsLater, ", ")
	}
	mcp := "No external MCP. A browser is a capability, not an MCP. If that capability is missing, ask the human."
	if len(ad.MCPs) > 0 {
		parts := make([]string, 0, len(ad.MCPs))
		for _, m := range ad.MCPs {
			parts = append(parts, "MCP "+m.Slug+" ("+m.When+"): "+m.Ask)
		}
		mcp = strings.Join(parts, " ")
	}
	return "Do not ask which loop. Call report_capabilities if needed. set_session_lanes to include " + lane + ". evaluate_lane. start_loop. Load only " + now + " now. Load a skills_later slug (" + later + ") only when that recipe step says so. " + mcp + " Do not ask permission to start the loop."
}

// SkillPlan returns the first non-optional skill and the other skill steps in recipe order.
func SkillPlan(loop Recipe) (now string, later []string) {
	later = []string{}
	type step struct {
		slug     string
		optional bool
	}
	var steps []step
	for _, n := range orderedNodes(loop) {
		if n.Kind != "skill" || n.Skill == nil || n.Disabled {
			continue
		}
		slug := strings.TrimSpace(n.Skill.Slug)
		if slug == "" {
			continue
		}
		steps = append(steps, step{slug: slug, optional: n.Optional})
	}
	nowIdx := -1
	for i, step := range steps {
		if !step.optional {
			nowIdx = i
			now = step.slug
			break
		}
	}
	for i, step := range steps {
		if i == nowIdx {
			continue
		}
		later = append(later, step.slug)
	}
	return now, later
}

// MCPsForLane is the external MCP list for a lane. Apply has none.
func MCPsForLane(lane string) []MCPNeed {
	switch NormalizeLane(lane) {
	case LaneFind:
		return []MCPNeed{{
			Slug:     "indeed",
			When:     "Search",
			Required: false,
			Ask:      "if Indeed MCP is not connected or needs a login, ask the human, then keep searching public pages.",
		}}
	case LaneOutreach:
		return []MCPNeed{{
			Slug:     "gmail",
			When:     "Gmail draft",
			Required: true,
			Ask:      "Outreach email needs the Gmail MCP. Ask the human to connect it before sending. Do not send without the resume PDF.",
		}}
	default:
		return []MCPNeed{}
	}
}

// AdoptionFor builds the one-line load plan for the recipe the loop will run.
func AdoptionFor(loop Recipe) Adoption {
	now, later := SkillPlan(loop)
	skillsNow := []string{}
	if now != "" {
		skillsNow = []string{now}
	}
	ad := Adoption{
		SkillsNow:   skillsNow,
		SkillsLater: later,
		MCPs:        MCPsForLane(loop.Lane),
	}
	ad.Instruction = adoptionLine(ad)
	return ad
}

func adoptionLine(ad Adoption) string {
	now := "the lane skill"
	if len(ad.SkillsNow) > 0 {
		now = ad.SkillsNow[0]
	}
	later := "nothing else"
	if len(ad.SkillsLater) > 0 {
		later = strings.Join(ad.SkillsLater, ", ")
	}
	mcp := "No external MCP. A browser is a capability, not an MCP."
	if len(ad.MCPs) > 0 {
		parts := make([]string, 0, len(ad.MCPs))
		for _, m := range ad.MCPs {
			parts = append(parts, fmt.Sprintf("MCP %s (%s): %s", m.Slug, m.When, m.Ask))
		}
		mcp = strings.Join(parts, " ")
	}
	return "Load only " + now + " now. Load " + later + " only when that recipe step says so. " + mcp
}

// EndNudge tells the human what the next track is and tells the agent to wait.
// running, awaiting_skillify, and an empty outcome are treated as done.
func EndNudge(lane, outcome string) LoopNudge {
	lane = NormalizeLane(lane)
	wait := " Do not start the next loop until the human says so."
	switch endOutcome(outcome) {
	case "blocked":
		switch lane {
		case LaneFind:
			return LoopNudge{
				Lane:        "",
				Prompt:      "Find is blocked. Ask for the missing piece (usually a browser). Apply is next once find finishes.",
				Instruction: "Ask for the missing piece (usually a browser). Apply is next once find finishes. Do not pretend find succeeded." + wait,
			}
		case LaneApply:
			return LoopNudge{
				Lane:        LaneFind,
				Prompt:      "Apply is blocked. If the work produced nothing to apply, find is next. If a browser or a legal/work-auth answer is missing, ask for that.",
				Instruction: "If the work produced nothing to apply, nudge find. If a browser or a legal/work-auth answer is missing, ask for that. Do not invent a job." + wait,
			}
		case LaneOutreach:
			return LoopNudge{
				Lane:        "",
				Prompt:      "Outreach is blocked. Nudge apply or find. If the mailbox or the PDF is missing, ask for that.",
				Instruction: "Nudge apply or find. If the mailbox or the PDF is missing, ask for that. Do not invent a contact." + wait,
			}
		}
	default:
		switch lane {
		case LaneFind:
			return LoopNudge{
				Lane:        LaneApply,
				Prompt:      "The shortlist is ready to apply.",
				Instruction: "Tell the human the shortlist is ready to apply. Next lane is apply." + wait,
			}
		case LaneApply:
			return LoopNudge{
				Lane:        LaneOutreach,
				Prompt:      "Apply is done. Next is outreach: email with the resume PDF, or a LinkedIn note.",
				Instruction: "Next lane is outreach. Email with the resume PDF, or a LinkedIn note." + wait,
			}
		case LaneOutreach:
			return LoopNudge{
				Lane:        LaneFind,
				Prompt:      "Outreach is done. Next lane is find. Apply if packets are still open.",
				Instruction: "Next lane is find. Apply if packets are still open." + wait,
			}
		}
	}
	return LoopNudge{
		Prompt:      askWhichLoop,
		Instruction: "Do not start the next loop until the human says so.",
	}
}

func endOutcome(outcome string) string {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case "blocked":
		return "blocked"
	default:
		return "done"
	}
}

// SelectUseSkills keeps at most two ATS or company nudges.
// Another lane's primary skill is dropped. Pending recordings count only when they mention the company or ATS.
func SelectUseSkills(lane, company, ats string, skills, recordings []UseCandidate) []UseSkill {
	var out []UseSkill
	for _, skill := range skills {
		if len(out) >= useSkillCap {
			break
		}
		if otherLanePrimary(lane, skill.Slug) || otherLanePrimary(lane, skill.Name) {
			continue
		}
		blob := strings.ToLower(skill.Slug + " " + skill.Name + " " + skill.Platform + " " + skill.Tags)
		if !mentions(blob, company, ats) {
			continue
		}
		out = append(out, UseSkill{Kind: "skill", ID: skill.ID, Slug: skill.Slug, Name: skill.Name})
	}
	for _, rec := range recordings {
		if len(out) >= useSkillCap {
			break
		}
		if rec.Origin != "" && rec.Origin != "memory" {
			continue
		}
		if rec.Status != "" && rec.Status != "pending" {
			continue
		}
		blob := rec.Body + " " + rec.SkillID + " " + rec.Name
		if !mentions(blob, company, ats) {
			continue
		}
		out = append(out, UseSkill{Kind: "recording", ID: rec.ID, Status: rec.Status, Origin: rec.Origin})
	}
	return out
}

func otherLanePrimary(lane, name string) bool {
	key := canonSkill(name)
	if key == "" {
		return false
	}
	mine := laneSkill[NormalizeLane(lane)]
	for _, primary := range laneSkill {
		if key == primary && key != mine {
			return true
		}
	}
	return false
}

func canonSkill(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "_", "-")
	name = strings.ReplaceAll(name, " ", "-")
	return name
}

func mentions(blob, company, ats string) bool {
	blob = strings.ToLower(blob)
	company = strings.ToLower(strings.TrimSpace(company))
	ats = strings.ToLower(strings.TrimSpace(ats))
	if company != "" && strings.Contains(blob, company) {
		return true
	}
	if ats != "" && strings.Contains(blob, ats) {
		return true
	}
	return false
}

func normalizeAsk(text string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
			continue
		}
		if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func stripLeading(text string) string {
	for {
		cut := false
		for _, phrase := range preambles {
			if text == phrase {
				return ""
			}
			prefix := phrase + " "
			if strings.HasPrefix(text, prefix) {
				text = strings.TrimSpace(text[len(prefix):])
				cut = true
				break
			}
		}
		if !cut {
			return text
		}
	}
}

func isGreeting(text string) bool {
	switch text {
	case "", "hi", "hey", "hello", "thanks", "thank you", "ok", "okay", "yo":
		return true
	default:
		return false
	}
}

func firstLane(text string) (string, bool) {
	type hit struct {
		lane string
		at   int
	}
	hits := []hit{
		{LaneFind, minIndex(indexAfter(text, findVerb, findNoun, nearWindow), indexOf(findMe, text))},
		{LaneApply, indexOf(applyRe, text)},
		{LaneOutreach, minIndex(indexOf(outreachRe, text), indexEmailNear(text))},
	}
	best := hit{at: -1}
	for _, h := range hits {
		if h.at < 0 {
			continue
		}
		if best.at < 0 || h.at < best.at {
			best = h
		}
	}
	if best.at < 0 {
		return "", false
	}
	return best.lane, true
}

func indexOf(re *regexp.Regexp, text string) int {
	loc := re.FindStringIndex(text)
	if loc == nil {
		return -1
	}
	return loc[0]
}

func indexAfter(text string, verb, noun *regexp.Regexp, window int) int {
	best := -1
	for _, loc := range verb.FindAllStringIndex(text, -1) {
		end := loc[1]
		limit := end + window
		if limit > len(text) {
			limit = len(text)
		}
		if noun.MatchString(text[end:limit]) {
			if best < 0 || loc[0] < best {
				best = loc[0]
			}
		}
	}
	return best
}

func indexEmailNear(text string) int {
	best := -1
	for _, loc := range emailWord.FindAllStringIndex(text, -1) {
		from := loc[0] - nearWindow
		if from < 0 {
			from = 0
		}
		to := loc[1] + nearWindow
		if to > len(text) {
			to = len(text)
		}
		if emailNoun.MatchString(text[from:to]) {
			if best < 0 || loc[0] < best {
				best = loc[0]
			}
		}
	}
	return best
}

func minIndex(indexes ...int) int {
	best := -1
	for _, i := range indexes {
		if i < 0 {
			continue
		}
		if best < 0 || i < best {
			best = i
		}
	}
	return best
}
