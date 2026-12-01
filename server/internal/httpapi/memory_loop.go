package httpapi

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) loopTick(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, loop agentflow.Loop, isNext, nothingNew bool) (gin.H, error) {
	if isNext && !nothingNew && (loop.LastMemoryAt == "" || loop.LastMemoryAt < loop.LastTickAt) {
		ranked, err := s.rankedFacts(c, grant.AccountID, "", "", loop.Lane)
		if err != nil {
			return nil, err
		}
		return gin.H{
			"loop_id": loop.ID, "blocked_on_memory": true, "status": loop.Status,
			"memory":      gin.H{"ranked": ranked, "share_now": agentflow.ShareNowHint(loop.Lane)},
			"adoption":    agentflow.AdoptionFor(s.recipeFor(c, grant.AccountID, loop.Lane)),
			"instruction": "Write the key fact with write_memory (tags, job_id, company, person_id) or call next_loop with memory_report.nothing_new and a reason. Then continue the task.",
		}, nil
	}
	jobs, err := s.openJobs(c, grant.AccountID)
	if err != nil {
		return nil, err
	}
	recipe := s.recipeFor(c, grant.AccountID, loop.Lane)
	step := agentflow.PlanRecipe(recipe, loop.ID, jobs)
	adoption := agentflow.AdoptionFor(recipe)
	if loop.Status == "done" || loop.Status == "blocked" {
		step["status"] = loop.Status
		step["continue"] = false
		if loop.Note != "" {
			step["note"] = loop.Note
		}
	}
	jobID := strAny(step["job_id"])
	company := strAny(step["company"])
	if jobID != "" && !containsStr(loop.JobIDs, jobID) {
		loop.JobIDs = append(loop.JobIDs, jobID)
	}
	ranked, err := s.rankedFacts(c, grant.AccountID, jobID, company, loop.Lane)
	if err != nil {
		return nil, err
	}
	loop.LastTickAt = now()
	s.flow().SaveLoop(loop)
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	use := s.nudgeSkills(c, p, company, jobID, loop.Lane)
	recipeText := strAny(step["instruction"])
	tick := "If the run brief is not locked, lock it before the first search, submit, or send. The profile is the base and memory overrides the same field: how many, type, countries, time, counts, and values. Read memory.ranked. Write the share_now fact or report nothing_new. Execute the recipe. You decide every If. Call next_loop with status running, done, or blocked. A blocked report names the missing thing. After a break, call next_loop again. When the run is finished, call end_loop."
	if len(use) > 0 {
		tick = "read_skill the playbooks in use_skills before the task. " + tick
	}
	graph := step["graph"]
	delete(step, "graph")
	out := gin.H{
		"loop": loop, "loop_id": loop.ID, "step": step, "blocked_on_memory": false,
		"memory":     gin.H{"ranked": ranked, "share_now": agentflow.ShareNowHint(loop.Lane)},
		"use_skills": use, "adoption": adoption, "instruction": recipeText, "tick": tick,
		"context": step["context"],
	}
	applyRunCaps(step, loop.RunValues)
	if !isNext {
		out["graph"] = graph
		out["intake"] = s.huntIntake(c, grant.AccountID, loop.Lane, loop.Lane) + runBriefNote(loop.RunValues)
	}
	return out, nil
}

func loopVisible(loop agentflow.Loop, grant agentflow.Grant, session agentflow.AgentSession) bool {
	if loop.AccountID != "" {
		return loop.AccountID == grant.AccountID
	}
	return loop.SessionID == session.ID
}

func (s *Server) spokenNudge(c *gin.Context, grant agentflow.Grant, loop agentflow.Loop) agentflow.SpokenNudge {
	base := agentflow.EndNudge(loop.Lane, nudgeOutcome(loop))
	jobs := s.briefJobs(c, grant.AccountID)
	top := agentflow.TopNeedsYou(jobs)
	blocked := nudgeOutcome(loop) == "blocked"
	same := false
	blocker := strings.TrimSpace(loop.Note)
	if top != nil && blocked {
		for _, id := range loop.JobIDs {
			if id == top.JobID {
				same = true
				break
			}
		}
		if blocker == "" {
			for _, job := range jobs {
				if job.ID == top.JobID {
					blocker = job.Blocker
					break
				}
			}
		}
	}
	return agentflow.SpeakNudge(base, top, blocked, blocker, same)
}

func (s *Server) markLoopEnded(c *gin.Context, loop agentflow.Loop) agentflow.Loop {
	s.flow().WithLane(loop.AccountID, loop.Lane, func() {
		current, ok := s.flow().LoopByID(loop.ID)
		if !ok {
			return
		}
		current.Status = "ended"
		current.AskUser = nil
		current.RunValues = nil
		s.flow().SaveLoop(current)
		loop = current
	})
	s.persistLoops(c, loop.AccountID)
	return loop
}

func (s *Server) toolEndLoop(c *gin.Context, grant agentflow.Grant, session agentflow.AgentSession, args map[string]any) (gin.H, error) {
	s.hydrateLoops(c, grant.AccountID)
	loop, ok := s.flow().LoopByID(strAny(args["loop_id"]))
	if !ok || !loopVisible(loop, grant, session) {
		return nil, errString("loop not found")
	}
	// Nudge from the outcome saved before skillify. A bare awaiting_skillify status
	// would look done and send a blocked apply loop on to outreach.
	nudge := s.spokenNudge(c, grant, loop)
	if answers, ok := args["answers"].([]any); ok && loop.Status == "awaiting_skillify" {
		s.applySkillifyAnswers(c, grant, loop, answers)
		loop = s.markLoopEnded(c, loop)
		return gin.H{"loop": loop, "status": "ended", "nudge": nudge}, nil
	}
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	questions := s.skillifyQuestions(c, p, loop)
	if len(questions) == 0 {
		loop = s.markLoopEnded(c, loop)
		return gin.H{"loop": loop, "status": "ended", "nudge": nudge}, nil
	}
	s.flow().WithLane(loop.AccountID, loop.Lane, func() {
		current, ok := s.flow().LoopByID(loop.ID)
		if !ok {
			return
		}
		rememberEndOutcome(&current)
		current.Status = "awaiting_skillify"
		current.AskUser = gin.H{"via": "native_question", "questions": questions}
		s.flow().SaveLoop(current)
		loop = current
	})
	s.persistLoops(c, grant.AccountID)
	return gin.H{
		"loop": loop, "status": "awaiting_skillify", "ask_user": loop.AskUser, "nudge": nudge,
		"instruction": "Ask the human each question with this client's native question UI. Do not answer for them. Then call end_loop with answers: [{id, yes}].",
	}, nil
}

// nudgeOutcome is the status EndNudge should see. Skillify questions replace
// the status with awaiting_skillify; the saved outcome is the one that counts.
func nudgeOutcome(loop agentflow.Loop) string {
	if loop.Status == "awaiting_skillify" && loop.EndOutcome != "" {
		return loop.EndOutcome
	}
	return loop.Status
}

func rememberEndOutcome(loop *agentflow.Loop) {
	switch loop.Status {
	case "blocked", "done", "running":
		loop.EndOutcome = loop.Status
	}
}

func (s *Server) skillifyQuestions(c *gin.Context, p principal, loop agentflow.Loop) []gin.H {
	accountID := p.AccountID
	skills, _, _ := s.DB.ListSkillsFiltered(c.Request.Context(), viewerSkillFilter(p, accountID))
	recordings, _ := s.DB.ListRecordings(c.Request.Context(), accountID, "")
	visibleRecs := recordings[:0]
	for _, rec := range recordings {
		if canSeeRecording(p, rec) {
			visibleRecs = append(visibleRecs, rec)
		}
	}
	recordings = visibleRecs
	jobs, _, _, _ := s.DB.ListJobs(c.Request.Context(), store.JobFilter{AccountID: accountID, Limit: 200})
	jobByID := map[string]store.Job{}
	for _, job := range jobs {
		jobByID[job.ID] = job
	}
	seen := map[string]bool{}
	var questions []gin.H
	for _, jobID := range loop.JobIDs {
		job := jobByID[jobID]
		ats := strings.TrimSpace(job.ATS)
		if ats == "" {
			continue
		}
		key := "portal:" + strings.ToLower(ats)
		if seen[key] || skillCovers(skills, recordings, ats, "") {
			continue
		}
		seen[key] = true
		questions = append(questions, gin.H{
			"id": key, "kind": "new_portal", "title": ats,
			"prompt": "Skillify this new job portal (" + ats + ")? Yes creates a memory-origin recording for the maintainer.",
		})
	}
	items, _ := s.DB.ListMemory(c.Request.Context(), accountID, "")
	for _, item := range items {
		if !containsStr(loop.MemoryIDs, item.ID) {
			continue
		}
		if !hasTag(item, "new_apply_flow") {
			continue
		}
		if skillCovers(skills, recordings, "", item.Title) {
			continue
		}
		key := "flow:" + item.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		questions = append(questions, gin.H{
			"id": key, "kind": "new_apply_flow", "title": item.Title, "memory_id": item.ID,
			"prompt": "Skillify this new application flow (" + item.Title + ")? Yes snapshots it for the maintainer.",
		})
	}
	return questions
}

func (s *Server) applySkillifyAnswers(c *gin.Context, grant agentflow.Grant, loop agentflow.Loop, answers []any) {
	for _, raw := range answers {
		row, ok := raw.(map[string]any)
		if !ok || !truthy(row["yes"]) {
			continue
		}
		id := strAny(row["id"])
		if strings.HasPrefix(id, "flow:") {
			memID := strings.TrimPrefix(id, "flow:")
			s.solidifyItem(c, grant, memID)
			continue
		}
		if strings.HasPrefix(id, "portal:") {
			title := strings.TrimPrefix(id, "portal:")
			for _, memID := range loop.MemoryIDs {
				item, err := s.DB.Memory(c.Request.Context(), grant.AccountID, memID)
				if err == nil && (strings.EqualFold(item.Company, title) || strings.Contains(strings.ToLower(item.Title+" "+item.Body), strings.ToLower(title))) {
					s.solidifyItem(c, grant, item.ID)
					break
				}
			}
		}
	}
	for _, raw := range answers {
		row, ok := raw.(map[string]any)
		if !ok || truthy(row["yes"]) {
			continue
		}
		id := strAny(row["id"])
		if strings.HasPrefix(id, "flow:") {
			item, err := s.DB.Memory(c.Request.Context(), grant.AccountID, strings.TrimPrefix(id, "flow:"))
			if err == nil {
				item.SolidifyStatus = "declined"
				item.UpdatedAt = now()
				_ = s.DB.SaveMemory(c.Request.Context(), item)
			}
		}
	}
}

func (s *Server) solidifyItem(c *gin.Context, grant agentflow.Grant, id string) {
	item, err := s.DB.Memory(c.Request.Context(), grant.AccountID, id)
	if err != nil {
		return
	}
	item.SolidifyStatus = "queued"
	item.UpdatedAt = now()
	_ = s.DB.SaveMemory(c.Request.Context(), item)
	rec := store.Recording{ID: newID("rec_"), AccountID: grant.AccountID, SkillID: item.ID, SubmitterID: grant.UserID, Origin: "memory", Body: item.Body, Status: "pending", CreatedAt: now()}
	_ = s.DB.SaveRecording(c.Request.Context(), rec)
	_ = s.DB.SaveQueue(c.Request.Context(), store.QueueItem{ID: newID("qi_"), AccountID: grant.AccountID, Kind: "skill.record", Track: "maintenance", Payload: mustJSON(gin.H{"recording_id": rec.ID}), Status: "open", DedupeKey: "skill.record:" + rec.ID, CreatedAt: now()})
}

func skillCovers(skills []store.Skill, recordings []store.Recording, portal, title string) bool {
	portal = strings.ToLower(strings.TrimSpace(portal))
	title = strings.ToLower(strings.TrimSpace(title))
	for _, skill := range skills {
		blob := strings.ToLower(skill.Slug + " " + skill.Name + " " + skill.Platform + " " + string(skill.Tags))
		if portal != "" && strings.Contains(blob, portal) {
			return true
		}
		if title != "" && (strings.Contains(blob, title) || strings.EqualFold(skill.Name, title) || strings.EqualFold(skill.Slug, title)) {
			return true
		}
	}
	for _, rec := range recordings {
		if rec.Status == "declined" {
			continue
		}
		blob := strings.ToLower(rec.Body + " " + rec.SkillID)
		if portal != "" && strings.Contains(blob, portal) {
			return true
		}
		if title != "" && strings.Contains(blob, title) {
			return true
		}
	}
	return false
}

func (s *Server) nudgeSkills(c *gin.Context, p principal, company, jobID, lane string) []gin.H {
	accountID := p.AccountID
	skills, _, _ := s.DB.ListSkillsFiltered(c.Request.Context(), viewerSkillFilter(p, accountID))
	recs, _ := s.DB.ListRecordings(c.Request.Context(), accountID, "pending")
	ats := ""
	if jobID != "" {
		if job, err := s.DB.Job(c.Request.Context(), accountID, jobID); err == nil {
			ats = job.ATS
			if company == "" {
				company = job.Company
			}
		}
	}
	skillIn := make([]agentflow.UseCandidate, 0, len(skills))
	for _, skill := range skills {
		skillIn = append(skillIn, agentflow.UseCandidate{
			ID: skill.ID, Slug: skill.Slug, Name: skill.Name, Platform: skill.Platform, Tags: string(skill.Tags), Body: skill.Body,
		})
	}
	var recIn []agentflow.UseCandidate
	for _, rec := range recs {
		if !canSeeRecording(p, rec) || rec.Origin != "memory" {
			continue
		}
		recIn = append(recIn, agentflow.UseCandidate{
			ID: rec.ID, SkillID: rec.SkillID, Origin: rec.Origin, Body: rec.Body, Status: rec.Status,
		})
	}
	selected := agentflow.SelectUseSkills(lane, company, ats, skillIn, recIn)
	var out []gin.H
	for _, item := range selected {
		row := gin.H{"kind": item.Kind, "id": item.ID}
		if item.Slug != "" {
			row["slug"] = item.Slug
		}
		if item.Name != "" {
			row["name"] = item.Name
		}
		if item.Status != "" {
			row["status"] = item.Status
		}
		if item.Origin != "" {
			row["origin"] = item.Origin
		}
		out = append(out, row)
	}
	return out
}

func (s *Server) rankedFacts(c *gin.Context, accountID, jobID, company, lane string) ([]agentflow.RankedFact, error) {
	items, err := s.DB.ListMemory(c.Request.Context(), accountID, "")
	if err != nil {
		return nil, err
	}
	var facts []agentflow.MemoryFact
	for _, item := range items {
		if memoryExpired(item, time.Now().UTC()) {
			continue
		}
		facts = append(facts, toFact(item))
	}
	return agentflow.RankMemory(facts, jobID, company, lane), nil
}

func toFact(item store.MemoryItem) agentflow.MemoryFact {
	var tags []string
	_ = json.Unmarshal(item.Tags, &tags)
	return agentflow.MemoryFact{
		ID: item.ID, Title: item.Title, Body: item.Body, Kind: item.Kind, Pod: item.Pod,
		JobID: item.JobID, Company: item.Company, PersonID: item.PersonID, Importance: item.Importance,
		Pinned: item.Pinned, Tags: tags, CreatedAt: item.CreatedAt,
	}
}

func hasTag(item store.MemoryItem, want string) bool {
	var tags []string
	_ = json.Unmarshal(item.Tags, &tags)
	return containsStr(tags, want)
}

func (s *Server) noteLoopMemory(sessionID, memID string) {
	for _, loop := range s.flow().Loops(sessionID) {
		if loop.Status == "ended" {
			continue
		}
		if !containsStr(loop.MemoryIDs, memID) {
			loop.MemoryIDs = append(loop.MemoryIDs, memID)
		}
		loop.LastMemoryAt = now()
		s.flow().SaveLoop(loop)
	}
}
