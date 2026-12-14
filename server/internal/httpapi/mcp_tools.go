package httpapi

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/sources"
	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) toolNormalizeHit(args map[string]any) (gin.H, error) {
	source := strings.TrimSpace(strAny(args["source"]))
	if source == "" {
		return nil, errString("source is required")
	}
	raw, ok := args["raw"]
	if !ok || raw == nil {
		return nil, errString("raw is required")
	}
	body, err := json.Marshal(raw)
	if err != nil {
		return nil, errString("raw must be one job object")
	}
	hit, err := sources.Normalize(source, body)
	if err != nil {
		return nil, errString(err.Error())
	}
	return gin.H{"source": source, "hit": hit, "create_job": createJobFromHit(hit)}, nil
}

func createJobFromHit(hit sources.Hit) gin.H {
	research := gin.H{
		"date_quality":    hit.DateQuality,
		"employment_type": hit.EmploymentType,
		"workplace":       hit.Workplace,
		"salary_present":  hit.SalaryPresent,
	}
	if hit.BoardPublishedAt != "" {
		research["board_published_at"] = hit.BoardPublishedAt
	}
	packet := gin.H{}
	if hit.ATS != "" {
		packet["ats"] = hit.ATS
	}
	if hit.URL != "" {
		packet["url"] = hit.URL
	}
	if hit.ListingURL != "" {
		packet["listing_url"] = hit.ListingURL
	}
	if hit.ReqID != "" {
		packet["req_id"] = hit.ReqID
	}
	if hit.Deadline != "" {
		packet["deadline"] = hit.Deadline
	}
	job := gin.H{
		"posted_at":    hit.PostedAt,
		"pay":          hit.Pay,
		"ats":          hit.ATS,
		"req_id":       hit.ReqID,
		"research":     research,
		"apply_packet": packet,
	}
	switch hit.Workplace {
	case "remote", "hybrid", "on-site":
		job["remote"] = hit.Workplace
	}
	return job
}

func (s *Server) toolWhoami(c *gin.Context, grant agentflow.Grant) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	return gin.H{
		"account_id": p.AccountID, "user_id": p.UserID, "role": p.Role, "track": p.Track,
		"kind": p.Kind, "actor": p.Actor, "auth": "mcp",
	}, nil
}

func (s *Server) toolOnboarding(c *gin.Context, grant agentflow.Grant) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	state := s.candidateState(c, grant.AccountID)
	return gin.H{
		"track": p.Track, "role": p.Role, "candidate": state,
		"hint": "Prefer MCP tools over HTTP. Read skills via read_skill / list_skills. Heartbeat via heartbeat.",
	}, nil
}

func (s *Server) toolGetCandidate(c *gin.Context, grant agentflow.Grant) (gin.H, error) {
	obj, err := s.Blobs.Get(c.Request.Context(), grant.AccountID, candidateKey)
	if err != nil {
		return gin.H{"present": false}, nil
	}
	return gin.H{"present": true, "yaml": string(obj.Content)}, nil
}

func (s *Server) toolDeleteJob(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if p.Role != "admin" {
		return nil, errString("only admin can delete jobs")
	}
	if err := s.DB.DeleteJob(c.Request.Context(), grant.AccountID, id); err != nil {
		return nil, errString("job not found")
	}
	s.invalidateJobs(c, grant.AccountID)
	return gin.H{"ok": true, "id": id}, nil
}

func (s *Server) toolStopJob(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	return s.toolSetStopped(c, grant, strAny(args["id"]), true, strAny(args["reason"]))
}

func (s *Server) toolPauseResumeJob(c *gin.Context, grant agentflow.Grant, id string, stopped bool) (gin.H, error) {
	return s.toolSetStopped(c, grant, id, stopped, "")
}

func (s *Server) toolSetStopped(c *gin.Context, grant agentflow.Grant, id string, stopped bool, reason string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if p.Role != "admin" {
		return nil, errString("only admin can stop or resume a job")
	}
	job, err := s.DB.Job(c.Request.Context(), grant.AccountID, id)
	if err != nil {
		return nil, errString("job not found")
	}
	job.Stopped = stopped
	if reason != "" {
		job.StopReason = reason
	}
	job.UpdatedAt = now()
	if err := s.DB.SaveJob(c.Request.Context(), job); err != nil {
		return nil, err
	}
	action := "resume"
	if stopped {
		action = "stop"
	}
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{
		AccountID: p.AccountID, TS: now(), JobID: job.ID, ActorRole: p.Role, Actor: p.Actor, Action: action, Note: job.StopReason,
	})
	s.invalidateJobs(c, grant.AccountID)
	return gin.H{"job": job}, nil
}

func (s *Server) toolQueuePush(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	kind := strAny(args["kind"])
	jobID := strAny(args["job_id"])
	if kind == "" {
		return nil, errString("kind is required")
	}
	if _, ok := kindTrack[kind]; !ok && !contains(queueKinds, kind) {
		return nil, errString("unknown queue kind")
	}
	if systemQueueKind(kind) && p.Role != "admin" {
		return nil, errString("apply.ready and outreach.ready are system-enqueued on job status")
	}
	if !contains(produceKinds(p.Role), kind) {
		return nil, errString("this track cannot push " + kind)
	}
	key := kind + ":" + jobID
	if jobID == "" {
		key = kind + ":" + random(4)
	}
	if existing, ok, _ := s.DB.QueueByDedupe(c.Request.Context(), p.AccountID, key); ok {
		return gin.H{"item": existing, "deduped": true}, nil
	}
	item := store.QueueItem{
		ID: newID("qi_"), AccountID: p.AccountID, Kind: kind, Track: kindTrack[kind], JobID: jobID,
		Payload: mustJSON(args["payload"]), Status: "open", DedupeKey: key, CreatedAt: now(),
	}
	if err := s.DB.SaveQueue(c.Request.Context(), item); err != nil {
		return nil, err
	}
	return gin.H{"item": item}, nil
}

func (s *Server) toolQueueClaim(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	allowed := consumeKinds(p.Role)
	if len(allowed) == 0 {
		return nil, errString("this principal cannot claim queue work")
	}
	kinds := allowed
	if raw, ok := args["kinds"].([]any); ok && len(raw) > 0 {
		kinds = nil
		for _, item := range raw {
			k := strAny(item)
			if contains(allowed, k) {
				kinds = append(kinds, k)
			}
		}
		if len(kinds) == 0 {
			return nil, errString("track cannot claim those kinds")
		}
	}
	limit := 1
	switch v := args["limit"].(type) {
	case float64:
		limit = int(v)
	case int:
		limit = v
	}
	if limit <= 0 {
		limit = 1
	}
	if limit > 8 {
		limit = 8
	}
	who := p.UserID
	if who == "" {
		who = p.Actor
	}
	lease := time.Now().UTC().Add(15 * time.Minute).Format(time.RFC3339)
	var claimed []store.QueueItem
	for i := 0; i < limit; i++ {
		item, ok, err := s.DB.ClaimQueue(c.Request.Context(), p.AccountID, who, kinds, now(), lease)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		claimed = append(claimed, item)
	}
	if claimed == nil {
		claimed = []store.QueueItem{}
	}
	return gin.H{"items": claimed, "count": len(claimed)}, nil
}

func (s *Server) toolQueueAck(c *gin.Context, grant agentflow.Grant, id string, ack bool) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	item, err := s.DB.QueueByID(c.Request.Context(), p.AccountID, id)
	if err != nil {
		return nil, errString("queue item not found")
	}
	if item.Status != "claimed" {
		return nil, errString("queue item is not claimed")
	}
	who := p.UserID
	if who == "" {
		who = p.Actor
	}
	if item.ClaimedBy != who && p.Role != "admin" {
		return nil, errString("only the claimant can change this queue item")
	}
	if ack {
		item.Status = "acked"
		item.LeaseUntil = ""
	} else {
		item.Attempts++
		if item.Attempts >= 5 {
			item.Status = "dead"
		} else {
			item.Status = "open"
			item.ClaimedBy = ""
			item.LeaseUntil = ""
		}
	}
	if err := s.DB.SaveQueue(c.Request.Context(), item); err != nil {
		return nil, err
	}
	return gin.H{"item": item}, nil
}

func (s *Server) toolQueueList(c *gin.Context, grant agentflow.Grant, mine bool) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	claimedBy, status := "", ""
	if mine {
		claimedBy = p.UserID
		if claimedBy == "" {
			claimedBy = p.Actor
		}
		status = "claimed"
	}
	items, err := s.DB.ListQueue(c.Request.Context(), p.AccountID, claimedBy, status)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []store.QueueItem{}
	}
	return gin.H{"items": items}, nil
}

func (s *Server) toolCreatePerson(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if p.Role != "outreach" && p.Role != "admin" {
		return nil, errString("only outreach or admin can write people")
	}
	name := strings.TrimSpace(strAny(args["name"]))
	if name == "" {
		return nil, errString("name is required")
	}
	person := store.Person{
		ID: newID("per_"), AccountID: p.AccountID, Name: name, Title: strAny(args["title"]),
		Company: strAny(args["company"]), JobID: strAny(args["job_id"]), Email: strAny(args["email"]),
		LinkedinURL: strAny(args["linkedin"]), Notes: strAny(args["notes"]),
		Touches: []byte("[]"), CreatedAt: now(), UpdatedAt: now(),
	}
	if !s.validLinks(c, p.AccountID, person) {
		return nil, errString("unknown job_id")
	}
	if err := s.DB.SavePerson(c.Request.Context(), person); err != nil {
		return nil, err
	}
	return gin.H{"person": person}, nil
}

func (s *Server) toolGetPerson(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if p.Role != "outreach" && p.Role != "admin" {
		return nil, errString("only outreach or admin can read people")
	}
	person, err := s.DB.Person(c.Request.Context(), p.AccountID, id)
	if err != nil {
		return nil, errString("person not found")
	}
	return gin.H{"person": person}, nil
}

func (s *Server) toolUpdatePerson(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if p.Role != "outreach" && p.Role != "admin" {
		return nil, errString("only outreach or admin can write people")
	}
	person, err := s.DB.Person(c.Request.Context(), p.AccountID, strAny(args["id"]))
	if err != nil {
		return nil, errString("person not found")
	}
	if v := strAny(args["name"]); v != "" {
		person.Name = v
	}
	if v := strAny(args["email"]); v != "" {
		person.Email = v
	}
	if v := strAny(args["linkedin"]); v != "" {
		person.LinkedinURL = v
	}
	if v := strAny(args["title"]); v != "" {
		person.Title = v
	}
	if v := strAny(args["notes"]); v != "" {
		person.Notes = v
	}
	if v := strAny(args["company"]); v != "" {
		person.Company = v
	}
	person.UpdatedAt = now()
	if err := s.DB.SavePerson(c.Request.Context(), person); err != nil {
		return nil, err
	}
	return gin.H{"person": person}, nil
}

func (s *Server) toolListSkills(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	limit := intAny(args["limit"], pageSizeDefault)
	if limit < 1 {
		limit = pageSizeDefault
	}
	if limit > pageSizeMax {
		limit = pageSizeMax
	}
	offset := intAny(args["offset"], 0)
	if offset < 0 {
		offset = 0
	}
	rows, total, err := s.DB.ListSkillsFiltered(c.Request.Context(), store.SkillFilter{
		AccountID: grant.AccountID, Scope: strAny(args["scope"]), Status: strAny(args["status"]), Tag: strAny(args["tag"]),
		ViewerUserID: p.UserID, ViewerAdmin: p.Role == "admin" || p.Role == "maintenance",
		Limit: limit, Offset: offset, Sort: "name",
	})
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []store.Skill{}
	}
	next := 0
	if offset+len(rows) < total {
		next = offset + len(rows)
	}
	return gin.H{"skills": skillSummaries(rows), "total": total, "limit": limit, "offset": offset, "next_offset": next}, nil
}

func (s *Server) toolGetSkill(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	skill, err := s.DB.Skill(c.Request.Context(), id)
	if err != nil {
		filter := viewerSkillFilter(p, grant.AccountID)
		skills, _, listErr := s.DB.ListSkillsFiltered(c.Request.Context(), filter)
		if listErr != nil {
			return nil, errString("skill not found")
		}
		var best store.Skill
		found := false
		for _, row := range skills {
			if (row.ID == id || row.Slug == id || row.Name == id) && canSeeSkill(p, row) && (!found || preferSkill(row, best)) {
				best = row
				found = true
			}
		}
		if found {
			s.noteSkillLoad(c, grant, best, "")
			return s.skillWithIntake(c, grant, best), nil
		}
		return nil, errString("skill not found")
	}
	if !canSeeSkill(p, skill) {
		return nil, errString("skill not found")
	}
	s.noteSkillLoad(c, grant, skill, "")
	return s.skillWithIntake(c, grant, skill), nil
}

func (s *Server) noteSkillLoad(c *gin.Context, grant agentflow.Grant, skill store.Skill, agentLabel string) {
	label := strings.TrimSpace(agentLabel)
	if label == "" {
		label = strings.TrimSpace(grant.ClientName)
	}
	if label == "" {
		label = "agent"
	}
	_ = s.DB.RecordSkillUse(c.Request.Context(), grant.AccountID, skill.ID, grant.UserID, label, time.Now().UTC().Format(time.RFC3339))
}

func (s *Server) toolListMCPs(c *gin.Context, grant agentflow.Grant) (gin.H, error) {
	rows, total, err := s.DB.ListMCPsFiltered(c.Request.Context(), store.MCPFilter{AccountID: grant.AccountID, Limit: pageSizeDefault})
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []store.MCP{}
	}
	next := 0
	if pageSizeDefault < total {
		next = pageSizeDefault
	}
	return gin.H{"mcps": mcpSummaries(rows), "total": total, "limit": pageSizeDefault, "offset": 0, "next_offset": next}, nil
}

func (s *Server) toolGetMCP(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	item, err := s.DB.MCP(c.Request.Context(), grant.AccountID, id)
	if err != nil {
		return nil, errString("mcp not found")
	}
	return gin.H{"mcp": redactMCP(item, grant.AccountID)}, nil
}

func (s *Server) toolDeleteMemory(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	item, err := s.DB.Memory(c.Request.Context(), grant.AccountID, id)
	if err != nil || !canReadPod(p, item.Pod) {
		return nil, errString("memory item not found")
	}
	if err := s.DB.DeleteMemory(c.Request.Context(), grant.AccountID, id); err != nil {
		return nil, errString("memory item not found")
	}
	s.invalidateRecall(c, grant.AccountID)
	return gin.H{"ok": true, "id": id}, nil
}

func (s *Server) toolSolidifyMemory(c *gin.Context, grant agentflow.Grant, id string) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	item, err := s.DB.Memory(c.Request.Context(), grant.AccountID, id)
	if err != nil || !canReadPod(p, item.Pod) {
		return nil, errString("memory item not found")
	}
	item.SolidifyStatus = "queued"
	item.UpdatedAt = now()
	_ = s.DB.SaveMemory(c.Request.Context(), item)
	rec := store.Recording{
		ID: newID("rec_"), AccountID: grant.AccountID, SkillID: item.ID, SubmitterID: p.UserID,
		Origin: "memory", Body: item.Body, Status: "pending", CreatedAt: now(),
	}
	_ = s.DB.SaveRecording(c.Request.Context(), rec)
	_ = s.DB.SaveQueue(c.Request.Context(), store.QueueItem{
		ID: newID("qi_"), AccountID: grant.AccountID, Kind: "skill.record", Track: "maintenance",
		Payload: mustJSON(gin.H{"recording_id": rec.ID}), Status: "open", DedupeKey: "skill.record:" + rec.ID, CreatedAt: now(),
	})
	s.invalidateRecall(c, grant.AccountID)
	return gin.H{"item": item, "recording": rec}, nil
}

func (s *Server) toolListEvents(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	limit := 50
	switch v := args["limit"].(type) {
	case float64:
		limit = int(v)
	case int:
		limit = v
	}
	events, err := s.DB.ListEvents(c.Request.Context(), grant.AccountID, strAny(args["job_id"]), limit)
	if err != nil {
		return nil, err
	}
	if events == nil {
		events = []store.Event{}
	}
	return gin.H{"events": events}, nil
}

func (s *Server) toolHeartbeat(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	p, err := s.principalFromGrant(c, grant)
	if err != nil {
		return nil, err
	}
	if p.UserID == "" {
		return gin.H{"ok": true, "compat": true}, nil
	}
	status := strAny(args["status"])
	if status == "" {
		status = "active"
	}
	pr := store.Presence{
		AccountID: p.AccountID, UserID: p.UserID, Status: status,
		TaskID: strAny(args["task_id"]), LastBeat: now(), UserAgent: "mcp",
	}
	_ = s.DB.SavePresence(c.Request.Context(), pr)
	return gin.H{"ok": true, "presence": pr}, nil
}

// applyJobToolPatch copies the decision fields find writes on create_job and update_job.
// A present key is stored, including an empty string. A missing key leaves the job alone.
func applyJobToolPatch(job *store.Job, args map[string]any) {
	setStr := func(key string, dest *string) {
		if _, ok := args[key]; !ok {
			return
		}
		*dest = strAny(args[key])
	}
	setStr("notes", &job.Notes)
	setStr("url", &job.URL)
	setStr("apply_url", &job.ApplyURL)
	setStr("location", &job.Location)
	setStr("description", &job.Description)
	setStr("expectations", &job.Expectations)
	setStr("pay", &job.Pay)
	if _, ok := args["posted_at"]; ok {
		canon, valid := canonicalPostedAt(strAny(args["posted_at"]))
		if !valid {
			job.PostedAt = ""
		} else {
			job.PostedAt = canon
		}
	}
	setStr("ats", &job.ATS)
	setStr("req_id", &job.ReqID)
	setStr("remote", &job.Remote)
	setStr("apply_kind", &job.ApplyKind)
	if raw, ok := args["sources"]; ok {
		job.Sources = mustJSON(raw)
	}
	if raw, ok := args["apply_packet"]; ok {
		job.ApplyPacket = mustJSON(raw)
	}
	if raw, ok := args["outreach_packet"]; ok {
		job.OutreachPacket = mustJSON(raw)
	}
	if raw, ok := args["proof"]; ok {
		job.Proof = mustJSON(raw)
	}
	if raw, ok := args["research"]; ok {
		job.Research = mustJSON(raw)
	}
	syncPacketFields(job)
}

// canonicalPostedAt stores nonempty timestamps as UTC RFC3339 ending in Z.
// Empty stays empty. A valid offset is converted. An invalid nonempty string is not stored.
func canonicalPostedAt(raw string) (string, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", true
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		parsed, err := time.Parse(layout, text)
		if err == nil {
			return parsed.UTC().Format(time.RFC3339), true
		}
	}
	return "", false
}

func syncPacketFields(job *store.Job) {
	if job.ApplyURL == "" {
		if u := packetString(job.ApplyPacket, "url"); u != "" {
			job.ApplyURL = u
		}
	}
	if job.URL == "" {
		if u := packetString(job.ApplyPacket, "listing_url"); u != "" {
			job.URL = u
		}
	}
	if job.ATS == "" {
		if u := packetString(job.ApplyPacket, "ats"); u != "" {
			job.ATS = u
		}
	}
	if job.ReqID == "" {
		if u := packetString(job.ApplyPacket, "req_id"); u != "" {
			job.ReqID = u
		}
	}
}

func packetString(raw json.RawMessage, key string) string {
	if len(raw) == 0 {
		return ""
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	return strAny(body[key])
}

func packetArgString(raw any, key string) string {
	packet, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	return strAny(packet[key])
}
