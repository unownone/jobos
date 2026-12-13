package httpapi

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

// gateRefusal is the start_loop / create_job / send refusal. The next missing field is in the payload.
type gateRefusal struct {
	msg       string
	field     string
	remaining int
	upload    string
}

func (g gateRefusal) Error() string { return g.msg }

func (g gateRefusal) payload() gin.H {
	out := gin.H{
		"error": g.msg, "missing_field": g.field, "remaining_after": g.remaining,
		"instruction": "Ask the human for this field and save the answer. Do not invent a candidate.",
	}
	if g.upload != "" {
		out["upload_url"] = g.upload
	}
	return out
}

type askState struct {
	Question string `json:"question"`
	Lane     string `json:"lane"`
	PrepJob  string `json:"prep_job,omitempty"`
	PrepMode string `json:"prep_mode,omitempty"`
}

func askKey(accountID string) string { return "product_ask:" + accountID }

func (s *Server) loadAsk(c *gin.Context, accountID string) askState {
	raw, err := s.DB.GetKV(c.Request.Context(), askKey(accountID))
	if err != nil || strings.TrimSpace(raw) == "" {
		return askState{}
	}
	var state askState
	if json.Unmarshal([]byte(raw), &state) != nil {
		return askState{}
	}
	return state
}

func (s *Server) saveAsk(c *gin.Context, accountID string, state askState) {
	raw, _ := json.Marshal(state)
	_ = s.DB.PutKV(c.Request.Context(), askKey(accountID), string(raw), now())
}

func (s *Server) profileText(c *gin.Context, accountID string) string {
	obj, err := s.Blobs.Get(c.Request.Context(), accountID, candidateKey)
	if err != nil {
		return ""
	}
	return string(obj.Content)
}

func (s *Server) writeProfile(c *gin.Context, accountID, text string) error {
	if err := s.Blobs.Put(c.Request.Context(), accountID, candidateKey, []byte(text), "text/yaml", "candidate.yaml"); err != nil {
		return err
	}
	_ = s.Cache.DeletePrefix(c.Request.Context(), "cand:"+accountID)
	return nil
}

func (s *Server) hasResume(c *gin.Context, accountID string) bool {
	_, err := s.Blobs.Get(c.Request.Context(), accountID, resumeKey)
	return err == nil
}

type gateProfile struct {
	name, email, timezone, remote, salary, window string
	titles, locations, seniority, domains         []string
	must, deals, sizes                            []string
	discovers, shortlist, applies, touches        string
	resume                                        bool
}

func (s *Server) loadGateProfile(c *gin.Context, accountID string) gateProfile {
	text := s.profileText(c, accountID)
	var p gateProfile
	p.name, p.email, p.titles, p.locations = parseProfile(text)
	var root map[string]any
	if yaml.Unmarshal([]byte(text), &root) == nil && root != nil {
		if p.timezone == "" {
			p.timezone = yamlScalar(preferYAML(root, "identity", "timezone"))
		}
		if p.remote == "" {
			p.remote = yamlScalar(preferYAML(root, "target", "remote"))
		}
		if p.salary == "" {
			p.salary = yamlScalar(preferYAML(root, "target", "salary_floor_usd"))
		}
		p.window = yamlScalar(preferYAML(root, "constraints", "search_window"))
		if len(p.seniority) == 0 {
			p.seniority = yamlList(preferYAML(root, "target", "seniority"))
		}
		if len(p.domains) == 0 {
			p.domains = yamlList(preferYAML(root, "target", "domains"))
		}
		if len(p.must) == 0 {
			p.must = yamlList(preferYAML(root, "target", "must_haves"))
		}
		if len(p.deals) == 0 {
			p.deals = yamlList(preferYAML(root, "target", "deal_breakers"))
		}
		if len(p.sizes) == 0 {
			p.sizes = yamlList(preferYAML(root, "target", "company_sizes"))
		}
		p.discovers = yamlScalar(preferYAML(root, "constraints", "max_discovers_per_cycle"))
		p.shortlist = yamlScalar(preferYAML(root, "constraints", "max_shortlist_per_cycle"))
		p.applies = yamlScalar(preferYAML(root, "constraints", "max_applies_per_day"))
		p.touches = yamlScalar(preferYAML(root, "constraints", "max_outreach_touches_per_person"))
		if p.timezone == "" {
			p.timezone = yamlScalar(root["timezone"])
		}
		if p.window == "" {
			p.window = yamlScalar(root["search_window"])
		}
	}
	p.resume = s.hasResume(c, accountID)
	return p
}

func preferYAML(root map[string]any, nest, key string) any {
	if nested, ok := root[nest].(map[string]any); ok {
		if value, ok := nested[key]; ok && yamlScalar(value) != "" {
			return value
		}
	}
	if value, ok := root[key]; ok {
		return value
	}
	return nil
}

func yamlScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return strings.TrimSpace(strings.ReplaceAll(strings.TrimSpace(jsonMust(typed)), "\n", " "))
	}
}

func jsonMust(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func yamlList(value any) []string {
	switch typed := value.(type) {
	case string:
		return splitCSV(typed)
	case []any:
		var out []string
		for _, item := range typed {
			if text := yamlScalar(item); text != "" {
				out = append(out, text)
			}
		}
		return out
	default:
		if text := yamlScalar(value); text != "" {
			return splitCSV(text)
		}
		return nil
	}
}

func splitCSV(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func laneFieldOrder(lane string) []string {
	fields := []string{"full_name", "title", "location"}
	switch agentflow.NormalizeLane(lane) {
	case agentflow.LaneApply, agentflow.LaneOutreach:
		return append(fields, "email", "resume")
	default:
		return fields
	}
}

func (p gateProfile) hasField(field string) bool {
	switch field {
	case "full_name":
		return strings.TrimSpace(p.name) != "" && !exampleName(p.name)
	case "title":
		return len(p.titles) > 0
	case "location":
		return len(p.locations) > 0
	case "email":
		return strings.Contains(p.email, "@") && !strings.EqualFold(p.email, "ada@example.com")
	case "resume":
		return p.resume
	default:
		return false
	}
}

func (p gateProfile) nextMissing(lane string) (field string, remaining int) {
	var missing []string
	for _, field := range laneFieldOrder(lane) {
		if !p.hasField(field) {
			missing = append(missing, field)
		}
	}
	if len(missing) == 0 {
		return "", 0
	}
	return missing[0], len(missing) - 1
}

func fieldQuestion(field string, remaining int) string {
	var ask string
	switch field {
	case "full_name":
		ask = "What is your real name?"
	case "title":
		ask = "What title should I look for?"
	case "location":
		ask = "Which location should I search?"
	case "email":
		ask = "What email should applications and outreach use?"
	case "resume":
		ask = "Upload your resume PDF."
	default:
		ask = "What should I save for " + field + "?"
	}
	return ask + " " + strconv.Itoa(remaining) + " required fields remain after this one."
}

func (s *Server) refuseLane(c *gin.Context, accountID, lane string) error {
	profile := s.loadGateProfile(c, accountID)
	field, remaining := profile.nextMissing(lane)
	if field == "" {
		return nil
	}
	s.saveAsk(c, accountID, askState{Question: field, Lane: agentflow.NormalizeLane(lane)})
	upload := ""
	if field == "resume" {
		upload = s.mintResumeUpload(c, accountID)
	}
	return gateRefusal{
		msg:       fieldQuestion(field, remaining),
		field:     field,
		remaining: remaining,
		upload:    upload,
	}
}

func mergeFlatYAML(existing string, set map[string]string) string {
	lines := strings.Split(existing, "\n")
	seen := map[string]bool{}
	var out []string
	skipList := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if skipList {
			if strings.HasPrefix(trim, "- ") {
				continue
			}
			skipList = false
		}
		replaced := false
		if trim != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && strings.Contains(trim, ":") {
			key, _, _ := strings.Cut(trim, ":")
			key = strings.TrimSpace(key)
			if value, ok := set[key]; ok {
				out = append(out, key+": "+value)
				seen[key] = true
				skipList = true
				replaced = true
			}
		}
		if !replaced {
			out = append(out, line)
		}
	}
	order := []string{
		"name", "email", "titles", "locations", "timezone", "seniority", "domains", "remote",
		"must_haves", "deal_breakers", "company_sizes", "salary_floor_usd", "search_window",
		"max_discovers_per_cycle", "max_shortlist_per_cycle", "max_applies_per_day", "max_outreach_touches_per_person",
	}
	for _, key := range order {
		value, ok := set[key]
		if !ok || seen[key] {
			continue
		}
		out = append(out, key+": "+value)
		seen[key] = true
	}
	for key, value := range set {
		if !seen[key] {
			out = append(out, key+": "+value)
		}
	}
	text := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if text == "" {
		return ""
	}
	return text + "\n"
}

func (s *Server) saveGateAnswer(c *gin.Context, accountID, field, text string) error {
	text = strings.TrimSpace(text)
	switch field {
	case "full_name":
		if text == "" || exampleName(text) {
			return errString("that is not a real name")
		}
		return s.writeProfile(c, accountID, mergeFlatYAML(s.profileText(c, accountID), map[string]string{"name": text}))
	case "title":
		return s.appendProfileList(c, accountID, "titles", text)
	case "location":
		return s.appendProfileList(c, accountID, "locations", text)
	case "email":
		if !strings.Contains(text, "@") || strings.EqualFold(text, "ada@example.com") {
			return errString("that email cannot be saved")
		}
		return s.writeProfile(c, accountID, mergeFlatYAML(s.profileText(c, accountID), map[string]string{"email": text}))
	case "resume":
		return nil
	default:
		return errString("unknown profile field")
	}
}

func (s *Server) appendProfileList(c *gin.Context, accountID, key, item string) error {
	item = strings.TrimSpace(item)
	if item == "" {
		return errString(key + " needs a value")
	}
	current := s.profileText(c, accountID)
	_, _, titles, locations := parseProfile(current)
	var list []string
	switch key {
	case "titles":
		list = titles
	case "locations":
		list = locations
	}
	for _, have := range splitCSV(item) {
		found := false
		for _, existing := range list {
			if strings.EqualFold(existing, have) {
				found = true
				break
			}
		}
		if !found {
			list = append(list, have)
		}
	}
	return s.writeProfile(c, accountID, mergeFlatYAML(current, map[string]string{key: strings.Join(list, ", ")}))
}

func (s *Server) toolRouteAsk(c *gin.Context, grant agentflow.Grant, session *agentflow.AgentSession, args map[string]any) gin.H {
	text := strAny(args["text"])
	state := s.loadAsk(c, grant.AccountID)
	if state.Question != "" {
		return s.answerOpen(c, grant, session, state, text)
	}
	if mode, ok := agentflow.PrepMode(text); ok {
		return s.beginPrep(c, grant, state, mode, text)
	}
	if out, ok := s.prepFollowUp(c, grant, state, text); ok {
		return out
	}
	decision := agentflow.RouteAsk(text)
	out := decisionMap(decision)
	if !decision.EnterLoop || decision.Lane == "" {
		return out
	}
	profile := s.loadGateProfile(c, grant.AccountID)
	field, remaining := profile.nextMissing(decision.Lane)
	if field == "" {
		s.saveAsk(c, grant.AccountID, askState{Lane: decision.Lane, PrepJob: state.PrepJob, PrepMode: state.PrepMode})
		return out
	}
	s.saveAsk(c, grant.AccountID, askState{Question: field, Lane: decision.Lane, PrepJob: state.PrepJob, PrepMode: state.PrepMode})
	out["missing_field"] = field
	out["remaining_after"] = remaining
	out["question"] = fieldQuestion(field, remaining)
	if field == "resume" {
		out["upload_url"] = s.mintResumeUpload(c, grant.AccountID)
	}
	out["instruction"] = strAny(out["instruction"]) + " Ask the next missing field before start_loop. Save the answer, then ask only the next gap. Do not invent a candidate."
	return out
}

func decisionMap(decision agentflow.AskDecision) gin.H {
	raw, _ := json.Marshal(decision)
	out := gin.H{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (s *Server) answerOpen(c *gin.Context, grant agentflow.Grant, session *agentflow.AgentSession, state askState, text string) gin.H {
	if strings.HasPrefix(state.Question, "brief:") {
		return s.answerBrief(c, grant, session, state, strings.TrimPrefix(state.Question, "brief:"), text)
	}
	if strings.HasPrefix(state.Question, "prep:") {
		return s.answerPrep(c, grant, state, strings.TrimPrefix(state.Question, "prep:"), text)
	}
	if state.Question == "resume" && !s.hasResume(c, grant.AccountID) {
		return s.gapOnly(c, grant.AccountID, state.Lane, "resume")
	}
	if state.Question != "resume" {
		if err := s.saveGateAnswer(c, grant.AccountID, state.Question, text); err != nil {
			profile := s.loadGateProfile(c, grant.AccountID)
			_, remaining := profile.nextMissing(state.Lane)
			return gin.H{
				"ask_user": true, "enter_loop": false, "specific": false, "lane": state.Lane,
				"missing_field": state.Question, "remaining_after": remaining,
				"question":   fieldQuestion(state.Question, remaining),
				"error":      err.Error(),
				"skills_now": []string{}, "skills_later": []string{},
				"instruction": "That answer was not saved. Ask the same field again. Do not invent a candidate.",
			}
		}
	}
	return s.gapOnly(c, grant.AccountID, state.Lane, "")
}

func (s *Server) gapOnly(c *gin.Context, accountID, lane, forced string) gin.H {
	profile := s.loadGateProfile(c, accountID)
	field, remaining := profile.nextMissing(lane)
	if forced != "" && field == "" {
		field = forced
	}
	if field != "" {
		s.saveAsk(c, accountID, askState{Question: field, Lane: lane})
		out := gin.H{
			"ask_user": true, "enter_loop": false, "specific": false, "lane": lane,
			"missing_field": field, "remaining_after": remaining,
			"question":   fieldQuestion(field, remaining),
			"skills_now": []string{}, "skills_later": []string{}, "mcps": []any{},
			"instruction": "The previous answer was saved. Ask this next gap only. Do not start a loop yet.",
		}
		if field == "resume" {
			out["upload_url"] = s.mintResumeUpload(c, accountID)
		}
		return out
	}
	if brief := profile.nextBrief(lane); brief != "" {
		s.saveAsk(c, accountID, askState{Question: "brief:" + brief, Lane: lane})
		return gin.H{
			"ask_user": true, "enter_loop": false, "specific": false, "lane": lane,
			"missing_field": "brief:" + brief, "remaining_after": 0,
			"question":   briefQuestion(brief),
			"skills_now": []string{}, "skills_later": []string{},
			"instruction": "The lane's required fields are saved. Ask this run-brief field only. A field they already named is locked. Say just this run when the answer should stay off the profile.",
		}
	}
	s.saveAsk(c, accountID, askState{Lane: lane})
	decision := agentflow.RouteAsk("find jobs")
	if lane == agentflow.LaneApply {
		decision = agentflow.RouteAsk("apply")
	}
	if lane == agentflow.LaneOutreach {
		decision = agentflow.RouteAsk("reach out")
	}
	out := decisionMap(decision)
	out["instruction"] = "The lane's required fields are saved. Lock any open run-brief field, then start_loop."
	return out
}

func (p gateProfile) nextBrief(lane string) string {
	switch agentflow.NormalizeLane(lane) {
	case agentflow.LaneFind:
		if p.shortlist == "" && p.discovers == "" {
			return "how_many"
		}
	case agentflow.LaneApply:
		if p.applies == "" {
			return "how_many"
		}
	case agentflow.LaneOutreach:
		if p.touches == "" {
			return "how_many"
		}
	}
	if len(p.titles) == 0 && len(p.seniority) == 0 && len(p.domains) == 0 {
		return "type"
	}
	if len(p.locations) == 0 {
		return "countries"
	}
	if p.window == "" {
		return "time"
	}
	if len(p.must) == 0 && len(p.deals) == 0 && p.remote == "" && p.salary == "" && len(p.sizes) == 0 {
		return "values"
	}
	return ""
}

func briefQuestion(field string) string {
	switch field {
	case "how_many":
		return "How many for this lane, including the cap?"
	case "type":
		return "What type: titles, seniority, and domains?"
	case "countries":
		return "Which countries should the search include? Home is not a search country until you say so."
	case "time":
		return "What timezone and search window should stand as the default?"
	case "values":
		return "What values: must-haves, deal-breakers, remote, company size, and salary floor?"
	default:
		return "What should I lock for " + field + "?"
	}
}

func (s *Server) answerBrief(c *gin.Context, grant agentflow.Grant, session *agentflow.AgentSession, state askState, field, text string) gin.H {
	value, just := stripJustThisRun(text)
	if strings.TrimSpace(value) == "" {
		return gin.H{
			"ask_user": true, "enter_loop": false, "lane": state.Lane,
			"missing_field": "brief:" + field, "question": briefQuestion(field),
			"skills_now": []string{}, "skills_later": []string{},
			"instruction": "Ask the same run-brief field again.",
		}
	}
	mapped := briefToProfile(state.Lane, field, value)
	if just {
		rememberRun(session, state.Lane, mapped)
		s.flow().UpdateSession(*session)
	} else if len(mapped) > 0 {
		_ = s.writeProfile(c, grant.AccountID, mergeFlatYAML(s.profileText(c, grant.AccountID), mapped))
	}
	profile := s.loadGateProfile(c, grant.AccountID)
	if just {
		// A this-run answer does not fill the profile, so the same field stays open
		// on the profile and must not be asked again before the loop starts.
		s.saveAsk(c, grant.AccountID, askState{Lane: state.Lane, PrepJob: state.PrepJob, PrepMode: state.PrepMode})
		return gin.H{
			"ask_user": false, "enter_loop": true, "lane": state.Lane,
			"saved": "just_this_run", "field": field,
			"skills_now": []string{}, "skills_later": []string{},
			"instruction": "That answer is for this run only. It is not on the profile and not in memory. It expires if this session ends before start_loop. After start_loop it lives on the loop until end_loop.",
		}
	}
	if next := profile.nextBrief(state.Lane); next != "" && next != field {
		s.saveAsk(c, grant.AccountID, askState{Question: "brief:" + next, Lane: state.Lane, PrepJob: state.PrepJob, PrepMode: state.PrepMode})
		return gin.H{
			"ask_user": true, "enter_loop": false, "lane": state.Lane,
			"missing_field": "brief:" + next, "question": briefQuestion(next),
			"skills_now": []string{}, "skills_later": []string{},
			"instruction": "Saved on the profile. Ask the next run-brief gap only.",
		}
	}
	s.saveAsk(c, grant.AccountID, askState{Lane: state.Lane, PrepJob: state.PrepJob, PrepMode: state.PrepMode})
	return gin.H{
		"ask_user": false, "enter_loop": true, "lane": state.Lane,
		"skills_now": []string{}, "skills_later": []string{},
		"instruction": "The run brief field is saved on the profile. start_loop when the human is ready. Do not start until they agree if a loop is not already the ask.",
	}
}

func stripJustThisRun(text string) (string, bool) {
	low := strings.ToLower(text)
	if !strings.Contains(low, "just this run") {
		return strings.TrimSpace(text), false
	}
	cleaned := text
	for _, phrase := range []string{"just this run", "Just this run", "JUST THIS RUN"} {
		cleaned = strings.ReplaceAll(cleaned, phrase, " ")
	}
	cleaned = strings.Trim(cleaned, " \t\r\n:-,")
	return strings.Join(strings.Fields(cleaned), " "), true
}

func rememberRun(session *agentflow.AgentSession, lane string, values map[string]string) {
	lane = agentflow.NormalizeLane(lane)
	if session.RunBrief == nil {
		session.RunBrief = map[string]map[string]string{}
	}
	if session.RunBrief[lane] == nil {
		session.RunBrief[lane] = map[string]string{}
	}
	for key, value := range values {
		session.RunBrief[lane][key] = value
	}
}

func briefToProfile(lane, field, answer string) map[string]string {
	switch field {
	case "how_many", "counts":
		return capsFromAnswer(lane, answer)
	case "type":
		return typeFromAnswer(answer)
	case "countries":
		return map[string]string{"locations": answer}
	case "time":
		if looksLikeZone(answer) && !strings.Contains(strings.ToLower(answer), "window") {
			return map[string]string{"timezone": answer}
		}
		if zone, window, both := splitTimeAnswer(answer); both {
			return map[string]string{"timezone": zone, "search_window": window}
		}
		return map[string]string{"search_window": answer}
	case "values":
		return valuesFromAnswer(answer)
	default:
		return nil
	}
}

func capsFromAnswer(lane, answer string) map[string]string {
	out := map[string]string{}
	low := strings.ToLower(answer)
	switch agentflow.NormalizeLane(lane) {
	case agentflow.LaneFind:
		if n := labeledInt(low, "discover"); n != "" {
			out["max_discovers_per_cycle"] = n
		}
		if n := labeledInt(low, "shortlist"); n != "" {
			out["max_shortlist_per_cycle"] = n
		}
		if len(out) == 0 {
			if n := firstInt(answer); n != "" {
				out["max_shortlist_per_cycle"] = n
			}
		}
	case agentflow.LaneApply:
		if n := firstInt(answer); n != "" {
			out["max_applies_per_day"] = n
		}
	case agentflow.LaneOutreach:
		if n := firstInt(answer); n != "" {
			out["max_outreach_touches_per_person"] = n
		}
	}
	return out
}

func typeFromAnswer(answer string) map[string]string {
	out := map[string]string{}
	var titles, seniority, domains []string
	for _, part := range splitCSV(answer) {
		low := strings.ToLower(part)
		switch {
		case strings.HasPrefix(low, "seniority "):
			seniority = append(seniority, strings.TrimSpace(part[len("seniority "):]))
		case strings.HasPrefix(low, "domain "):
			domains = append(domains, strings.TrimSpace(part[len("domain "):]))
		default:
			titles = append(titles, part)
		}
	}
	if len(titles) > 0 {
		out["titles"] = strings.Join(titles, ", ")
	}
	if len(seniority) > 0 {
		out["seniority"] = strings.Join(seniority, ", ")
	}
	if len(domains) > 0 {
		out["domains"] = strings.Join(domains, ", ")
	}
	return out
}

func valuesFromAnswer(answer string) map[string]string {
	out := map[string]string{}
	var must, deals, sizes []string
	for _, part := range splitCSV(answer) {
		low := strings.ToLower(part)
		switch {
		case strings.HasPrefix(low, "deal"):
			deals = append(deals, strings.TrimSpace(strings.TrimPrefix(part, part[:indexAfterLabel(part)])))
		case strings.HasPrefix(low, "remote"):
			out["remote"] = strings.TrimSpace(strings.TrimPrefix(low, "remote"))
			out["remote"] = strings.Trim(out["remote"], ": ")
		case strings.HasPrefix(low, "size") || strings.Contains(low, "company size"):
			sizes = append(sizes, strings.Trim(strings.TrimPrefix(low, "company size"), ": "))
		case strings.Contains(low, "salary"):
			if n := firstInt(part); n != "" {
				out["salary_floor_usd"] = n
			}
		default:
			must = append(must, part)
		}
	}
	if len(must) > 0 {
		out["must_haves"] = strings.Join(must, ", ")
	}
	if len(deals) > 0 {
		out["deal_breakers"] = strings.Join(deals, ", ")
	}
	if len(sizes) > 0 {
		out["company_sizes"] = strings.Join(sizes, ", ")
	}
	if len(out) == 0 {
		out["must_haves"] = answer
	}
	return out
}

func indexAfterLabel(part string) int {
	if i := strings.Index(part, ":"); i >= 0 {
		return i + 1
	}
	if i := strings.Index(part, " "); i >= 0 {
		return i + 1
	}
	return 0
}

func looksLikeZone(answer string) bool {
	text := strings.TrimSpace(answer)
	if text == "" {
		return false
	}
	if strings.EqualFold(text, "utc") || strings.Contains(text, "/") {
		return true
	}
	return false
}

func splitTimeAnswer(answer string) (zone, window string, both bool) {
	if strings.Contains(answer, "/") {
		parts := strings.SplitN(answer, " ", 2)
		if len(parts) == 2 && strings.Contains(parts[0], "/") {
			return parts[0], strings.TrimSpace(parts[1]), true
		}
	}
	return "", "", false
}

func firstInt(text string) string {
	var b strings.Builder
	seen := false
	for _, r := range text {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
			seen = true
			continue
		}
		if seen {
			break
		}
	}
	return b.String()
}

func labeledInt(text, label string) string {
	i := strings.Index(text, label)
	if i < 0 {
		return ""
	}
	return firstInt(text[i+len(label):])
}

func (s *Server) openingBrief(c *gin.Context, accountID string) agentflow.OpeningBrief {
	s.hydrateLoops(c, accountID)
	jobs, _, _, err := s.DB.ListJobs(c.Request.Context(), storeJobFilter(accountID))
	if err != nil {
		return agentflow.OpeningBrief{Rows: []agentflow.BriefRow{}}
	}
	var rows []agentflow.BriefJob
	for _, job := range jobs {
		rows = append(rows, agentflow.BriefJob{
			ID: job.ID, Company: job.Company, Title: job.Title, Status: job.Status,
			UpdatedAt: job.UpdatedAt, Stopped: job.Stopped, Blocker: job.Notes,
		})
	}
	var running []agentflow.RunningLoopLine
	for _, loop := range s.flow().AccountLoops(accountID) {
		if loop.Status == "ended" {
			continue
		}
		running = append(running, agentflow.RunningLoopLine{Lane: loop.Lane, Status: loop.Status})
	}
	return agentflow.BuildBrief(rows, running)
}

func (s *Server) briefJobs(c *gin.Context, accountID string) []agentflow.BriefJob {
	jobs, _, _, err := s.DB.ListJobs(c.Request.Context(), storeJobFilter(accountID))
	if err != nil {
		return nil
	}
	var rows []agentflow.BriefJob
	for _, job := range jobs {
		rows = append(rows, agentflow.BriefJob{
			ID: job.ID, Company: job.Company, Title: job.Title, Status: job.Status,
			UpdatedAt: job.UpdatedAt, Stopped: job.Stopped, Blocker: firstText(job.Notes, blockerFrom(job)),
		})
	}
	return rows
}

func (s *Server) hydrateLoops(c *gin.Context, accountID string) {
	if accountID == "" {
		return
	}
	raw, err := s.DB.GetKV(c.Request.Context(), "loops:"+accountID)
	if err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	var loops []agentflow.Loop
	if json.Unmarshal([]byte(raw), &loops) != nil {
		return
	}
	s.flow().MergeAccountLoops(accountID, loops)
}

func (s *Server) persistLoops(c *gin.Context, accountID string) {
	if accountID == "" {
		return
	}
	raw, err := json.Marshal(s.flow().AccountLoops(accountID))
	if err != nil {
		return
	}
	_ = s.DB.PutKV(c.Request.Context(), "loops:"+accountID, string(raw), now())
}

func applyRunCaps(step map[string]any, values map[string]string) {
	if len(values) == 0 || step == nil {
		return
	}
	ctx, _ := step["context"].(map[string]any)
	if ctx == nil {
		ctx = map[string]any{}
		step["context"] = ctx
	}
	for _, key := range []string{"max_shortlist_per_cycle", "max_discovers_per_cycle", "max_applies_per_day", "max_outreach_touches_per_person"} {
		raw := values[key]
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			continue
		}
		ctx[key] = n
		if key == "max_shortlist_per_cycle" {
			ctx["shortlist_cap"] = n
		}
	}
	step["run_values"] = values
}

func storeJobFilter(accountID string) store.JobFilter {
	return store.JobFilter{AccountID: accountID, Limit: 500}
}

func blockerFrom(job store.Job) string {
	if strings.TrimSpace(job.Notes) != "" {
		return strings.TrimSpace(job.Notes)
	}
	var research map[string]any
	if json.Unmarshal(job.Research, &research) != nil {
		return ""
	}
	if text := yamlScalar(research["blocker"]); text != "" {
		return text
	}
	return ""
}

func runBriefNote(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## This run only\n")
	for key, value := range values {
		b.WriteString("- " + key + ": " + value + "\n")
	}
	b.WriteString("These replace the profile for this loop, including a cap. They expire at end_loop.\n")
	return b.String()
}
