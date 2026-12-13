package httpapi

import (
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

const interviewPrepSkill = `---
name: interview-prep
description: Build an interview pack from the stored posting and mock from that pack. The server does not write questions and stores no score.
role: prep
tags: [prep]
kind: skill
slug: interview-prep
---

# Interview prep

This is one skill with two modes. "Prep me" builds the pack. "Interview me" mocks from that pack. Prep is not a lane and not a loop. Do not load find, apply, or outreach for this turn.

The server returns excerpts from the stored scraped posting, the matching profile lines, and the gaps between them. Phrase at most six questions, and only from those excerpts. "Keep going" starts another sitting of at most six. Do not add topics that are not in the excerpts. Do not score the person. The server stores no score.

At the end of a sitting, write a debrief and send it as a message that starts with "debrief:". The server appends it to the debrief already on the job. You may draft one forward step — confirm the interview, send a thank-you, or ask for the next conversation — as a message that starts with "draft:". A new draft replaces the unsent body. Send the draft only after the person says so. Before the mailbox sends, authorize it: the message is "send the draft", or save_prep send is "authorize". The server checks the outreach gate then. A missing email or resume PDF refuses the send; do not deliver it. When the server authorizes, send from the connected mailbox and attach the resume PDF on email. Then say "sent" when that authorized send worked, or "send failed" when it did not. "sent" only records a send the server already authorized. A recorded send clears the draft. A failed send leaves it.

The round type is read from the job. When it has none, ask, and the server saves one of screen, onsite, or later.

If the scraped posting text is missing, stop. Ask the person to store it. Do not invent a posting or questions.

The offer step summarizes the terms stored on the job against the profile. Do not draft a counteroffer.

Do not invent employers, dates, metrics, or a reason for a rejection. Easy Apply stays off.
`

type prepPack struct {
	Mode        string   `json:"mode,omitempty"`
	JobID       string   `json:"job_id,omitempty"`
	Company     string   `json:"company,omitempty"`
	Title       string   `json:"title,omitempty"`
	Round       string   `json:"round,omitempty"`
	Excerpts    []string `json:"excerpts,omitempty"`
	Matches     []string `json:"matches,omitempty"`
	Gaps        []string `json:"gaps,omitempty"`
	Debrief     []string `json:"debrief,omitempty"`
	Draft       string   `json:"draft,omitempty"`
	Offer       string   `json:"offer,omitempty"`
	Blocked     string   `json:"blocked,omitempty"`
	Question    string   `json:"question,omitempty"`
	Instruction string   `json:"instruction"`
}

type storedPrep struct {
	Pack           prepPack `json:"pack"`
	Debriefs       []string `json:"debriefs"`
	Draft          string   `json:"draft"`
	Round          string   `json:"round"`
	Offer          string   `json:"offer_terms"`
	SendAuthorized bool     `json:"send_authorized,omitempty"`
}

func (s *Server) beginPrep(c *gin.Context, grant agentflow.Grant, state askState, mode, text string) gin.H {
	pack := s.buildPrep(c, grant.AccountID, mode, text)
	next := askState{Lane: state.Lane, PrepMode: mode, PrepJob: pack.JobID}
	if pack.Question != "" && pack.Blocked == "" {
		if pack.JobID == "" {
			next.Question = "prep:job"
		} else if pack.Round == "" && strings.Contains(pack.Question, "round") {
			next.Question = "prep:round"
			next.PrepJob = pack.JobID
		}
	}
	s.saveAsk(c, grant.AccountID, next)
	instruction := "Load interview-prep. Do not start a lane and do not load find, apply, or outreach. "
	if pack.Blocked != "" {
		instruction += pack.Blocked
	} else if pack.Question != "" {
		instruction += pack.Question
	} else if mode == "mock" {
		instruction += "Ask at most six questions, and only from the excerpts. The server stores no score."
	} else {
		instruction += "Use the excerpts, matches, and gaps. Do not write questions the excerpts do not support."
	}
	return gin.H{
		"specific": true, "enter_loop": false, "ask_user": pack.Question != "" && pack.Blocked == "",
		"lane": "", "skills_now": []string{"interview-prep"}, "skills_later": []string{}, "mcps": []agentflow.MCPNeed{},
		"question": pack.Question, "prep": pack, "instruction": instruction,
	}
}

func (s *Server) prepFollowUp(c *gin.Context, grant agentflow.Grant, state askState, text string) (gin.H, bool) {
	norm := strings.ToLower(strings.TrimSpace(text))
	jobID := state.PrepJob
	hasJob := jobID != ""
	switch {
	case strings.HasPrefix(norm, "debrief:"):
		return s.appendDebrief(c, grant, jobID, strings.TrimSpace(text[len("debrief:"):])), true
	case strings.HasPrefix(norm, "draft:"):
		return s.saveDraft(c, grant, jobID, strings.TrimSpace(text[len("draft:"):])), true
	case hasJob && sendAuthRequest(norm):
		return s.authorizeSend(c, grant, jobID), true
	case hasJob && (norm == "sent" || norm == "send succeeded" || norm == "send ok"):
		return s.finishSend(c, grant, jobID, true), true
	case hasJob && (norm == "send failed" || norm == "could not send"):
		return s.finishSend(c, grant, jobID, false), true
	case hasJob && norm == "keep going":
		pack := s.packForJob(c, grant.AccountID, jobID, state.PrepMode)
		pack.Instruction = "Start another sitting of at most six questions, only from these excerpts."
		return gin.H{
			"specific": true, "enter_loop": false, "skills_now": []string{"interview-prep"},
			"skills_later": []string{}, "prep": pack, "instruction": pack.Instruction,
		}, true
	default:
		return nil, false
	}
}

func (s *Server) answerPrep(c *gin.Context, grant agentflow.Grant, state askState, kind, text string) gin.H {
	switch kind {
	case "job":
		return s.beginPrep(c, grant, state, firstText(state.PrepMode, "pack"), text)
	case "round":
		round := canonRound(text)
		if round == "" {
			return gin.H{
				"ask_user": true, "enter_loop": false, "specific": true,
				"skills_now": []string{"interview-prep"}, "skills_later": []string{},
				"question":    "Which round is this: screen, onsite, or later?",
				"instruction": "Save one of screen, onsite, or later on the job. Do not start a lane.",
			}
		}
		_ = s.writePrep(c, grant.AccountID, state.PrepJob, func(prep *storedPrep) {
			prep.Round = round
		})
		s.saveAsk(c, grant.AccountID, askState{Lane: state.Lane, PrepJob: state.PrepJob, PrepMode: state.PrepMode})
		pack := s.packForJob(c, grant.AccountID, state.PrepJob, state.PrepMode)
		return gin.H{
			"ask_user": false, "enter_loop": false, "specific": true,
			"skills_now": []string{"interview-prep"}, "skills_later": []string{},
			"prep": pack, "instruction": "The round is saved. Continue from the excerpts. Ask at most six questions.",
		}
	default:
		return s.beginPrep(c, grant, state, firstText(state.PrepMode, "pack"), text)
	}
}

func canonRound(text string) string {
	low := strings.ToLower(strings.TrimSpace(text))
	switch {
	case strings.Contains(low, "onsite") || strings.Contains(low, "on-site") || strings.Contains(low, "on site"):
		return "onsite"
	case strings.Contains(low, "later"):
		return "later"
	case strings.Contains(low, "screen"):
		return "screen"
	default:
		return ""
	}
}

func (s *Server) buildPrep(c *gin.Context, accountID, mode, text string) prepPack {
	job, question := s.resolvePrepJob(c, accountID, text)
	pack := prepPack{Mode: mode, Instruction: "Ask at most six questions, and only from the excerpts. The server stores no score."}
	if question != "" {
		pack.Question = question
		return pack
	}
	if job.ID == "" {
		pack.Question = "Which job should I prep?"
		return pack
	}
	return s.fillPrep(c, accountID, mode, text, job)
}

func (s *Server) fillPrep(c *gin.Context, accountID, mode, text string, job store.Job) prepPack {
	pack := prepPack{Mode: mode, Instruction: "Ask at most six questions, and only from the excerpts. The server stores no score."}
	pack.JobID = job.ID
	pack.Company = job.Company
	pack.Title = job.Title
	posting := strings.TrimSpace(job.Description + "\n" + job.Expectations)
	if posting == "" {
		pack.Blocked = "The scraped posting text is not stored on this job. Store it before prep. Do not invent questions."
		pack.Instruction = pack.Blocked
		return pack
	}
	stored := readPrep(job)
	round := stored.Round
	if round == "" {
		pack.Round = ""
		pack.Question = "Which round is this: screen, onsite, or later?"
		pack.Excerpts = excerpts(posting)
		pack.Instruction = "Ask the round before the questions. Save screen, onsite, or later."
		return pack
	}
	profile := s.profileText(c, accountID)
	pack.Round = round
	pack.Excerpts = excerpts(posting)
	pack.Matches = matchingLines(profile, posting)
	pack.Gaps = gapLines(posting, profile)
	pack.Debrief = stored.Debriefs
	pack.Draft = stored.Draft
	if job.Status == "offer" || strings.Contains(strings.ToLower(text), "offer") {
		pack.Offer = offerSummary(job, stored, profile)
		pack.Instruction = "Summarize the stored terms against the profile. Do not draft a counteroffer. " + pack.Instruction
	}
	if mode == "mock" {
		pack.Instruction = "Mock this round. Ask at most six questions, and only from the excerpts. The server stores no score."
	}
	_ = s.writePrep(c, accountID, job.ID, func(prep *storedPrep) {
		prep.Pack = pack
		prep.Round = round
	})
	return pack
}

func (s *Server) packForJob(c *gin.Context, accountID, jobID, mode string) prepPack {
	job, err := s.DB.Job(c.Request.Context(), accountID, jobID)
	if err != nil {
		return prepPack{Blocked: "That job is not on this account.", Instruction: "Ask which job to prep."}
	}
	return s.fillPrep(c, accountID, firstText(mode, "pack"), job.Company, job)
}

func (s *Server) resolvePrepJob(c *gin.Context, accountID, text string) (store.Job, string) {
	jobs, _, _, err := s.DB.ListJobs(c.Request.Context(), storeJobFilter(accountID))
	if err != nil {
		return store.Job{}, "Jobs could not be read. Retry before prep."
	}
	hits := jobsNamedIn(jobs, text)
	if len(hits) == 1 {
		return hits[0], ""
	}
	if len(hits) > 1 {
		return store.Job{}, whichPosting(hits)
	}
	// The message names no job. Use the single chatting, interview, or offer
	// job. Do not keep a previous prep job when several are active, and do
	// not keep it when the new message named more than one posting.
	var active []store.Job
	for _, job := range jobs {
		if job.Stopped {
			continue
		}
		switch job.Status {
		case "chatting", "interview", "offer":
			active = append(active, job)
		}
	}
	if len(active) == 1 {
		return active[0], ""
	}
	if len(active) == 0 {
		return store.Job{}, "Which job should I prep? Name the company or title."
	}
	return store.Job{}, whichPosting(active)
}

func whichPosting(jobs []store.Job) string {
	var names []string
	for _, job := range jobs {
		names = append(names, strings.TrimSpace(job.Company+" "+job.Title))
	}
	return "Which posting should I prep? " + strings.Join(names, "; ")
}

func jobsNamedIn(jobs []store.Job, text string) []store.Job {
	low := strings.ToLower(text)
	var specific, companyHits, titleHits, idHits []store.Job
	for _, job := range jobs {
		company := strings.ToLower(strings.TrimSpace(job.Company))
		title := strings.ToLower(strings.TrimSpace(job.Title))
		companyOK := company != "" && strings.Contains(low, company)
		titleOK := title != "" && len(title) > 3 && strings.Contains(low, title)
		if companyOK && titleOK {
			specific = append(specific, job)
			continue
		}
		if companyOK {
			companyHits = append(companyHits, job)
			continue
		}
		if titleOK {
			titleHits = append(titleHits, job)
			continue
		}
		if job.ID != "" && strings.Contains(low, strings.ToLower(job.ID)) {
			idHits = append(idHits, job)
		}
	}
	if len(specific) > 0 {
		return specific
	}
	if len(companyHits) > 0 {
		return companyHits
	}
	if len(titleHits) > 0 {
		return titleHits
	}
	return idHits
}

func excerpts(posting string) []string {
	var chunks []string
	for _, line := range strings.Split(posting, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, sentence := range strings.Split(line, ". ") {
			sentence = strings.TrimSpace(sentence)
			if len(sentence) < 40 {
				continue
			}
			if len(sentence) > 280 {
				sentence = sentence[:280]
			}
			chunks = append(chunks, sentence)
			if len(chunks) == 8 {
				return chunks
			}
		}
	}
	if len(chunks) == 0 {
		text := strings.Join(strings.Fields(posting), " ")
		if text != "" {
			if len(text) > 280 {
				text = text[:280]
			}
			chunks = append(chunks, text)
		}
	}
	return chunks
}

func matchingLines(profile, posting string) []string {
	lowPost := strings.ToLower(posting)
	var lines []string
	for _, line := range strings.Split(profile, "\n") {
		item := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- "))
		if item == "" || strings.HasSuffix(item, ":") {
			continue
		}
		_, value, ok := strings.Cut(item, ":")
		text := item
		if ok {
			text = strings.TrimSpace(value)
		}
		if len(text) < 3 {
			continue
		}
		if strings.Contains(lowPost, strings.ToLower(text)) {
			lines = append(lines, text)
		}
	}
	if len(lines) > 8 {
		lines = lines[:8]
	}
	return lines
}

func gapLines(posting, profile string) []string {
	lowProfile := strings.ToLower(profile)
	var gaps []string
	for _, line := range strings.Split(posting, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 20 {
			continue
		}
		low := strings.ToLower(line)
		if !strings.Contains(low, "experience") && !strings.Contains(low, "required") && !strings.Contains(low, "years") {
			continue
		}
		words := strings.Fields(low)
		missing := false
		for _, word := range words {
			word = strings.Trim(word, ".,;:")
			if len(word) < 5 {
				continue
			}
			if !strings.Contains(lowProfile, word) {
				missing = true
				break
			}
		}
		if missing {
			gaps = append(gaps, line)
		}
		if len(gaps) == 6 {
			break
		}
	}
	return gaps
}

func offerSummary(job store.Job, prep storedPrep, profile string) string {
	terms := strings.TrimSpace(prep.Offer)
	if terms == "" {
		terms = strings.TrimSpace(job.Pay)
	}
	if terms == "" {
		return "No terms are stored on this job. Ask the person to paste the offer. Do not draft a counteroffer."
	}
	return "Stored terms: " + terms + ". Profile lines to compare: " + compactProfile(profile) + ". Do not draft a counteroffer."
}

func compactProfile(profile string) string {
	text := strings.Join(strings.Fields(profile), " ")
	if len(text) > 240 {
		text = text[:240]
	}
	if text == "" {
		return "none stored"
	}
	return text
}

func readPrep(job store.Job) storedPrep {
	var research map[string]any
	if json.Unmarshal(job.Research, &research) != nil {
		return storedPrep{}
	}
	raw, ok := research["prep"]
	if !ok {
		return storedPrep{}
	}
	encoded, _ := json.Marshal(raw)
	var prep storedPrep
	_ = json.Unmarshal(encoded, &prep)
	return prep
}

func (s *Server) writePrep(c *gin.Context, accountID, jobID string, edit func(*storedPrep)) error {
	if jobID == "" {
		return errString("prep needs a job")
	}
	job, err := s.DB.Job(c.Request.Context(), accountID, jobID)
	if err != nil {
		return errString("job not found")
	}
	var research map[string]any
	if json.Unmarshal(job.Research, &research) != nil || research == nil {
		research = map[string]any{}
	}
	prep := readPrep(job)
	edit(&prep)
	research["prep"] = prep
	job.Research = mustJSON(research)
	job.UpdatedAt = now()
	return s.DB.SaveJob(c.Request.Context(), job)
}

func (s *Server) appendDebrief(c *gin.Context, grant agentflow.Grant, jobID, text string) gin.H {
	text = strings.TrimSpace(text)
	if text == "" {
		return gin.H{"error": "The debrief was empty.", "instruction": "Send the debrief again, starting with debrief:."}
	}
	if jobID == "" {
		pack := s.buildPrep(c, grant.AccountID, "pack", text)
		jobID = pack.JobID
	}
	if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) {
		prep.Debriefs = append(prep.Debriefs, text)
	}); err != nil {
		return gin.H{"error": err.Error(), "instruction": "The debrief was not stored."}
	}
	return gin.H{
		"specific": true, "enter_loop": false, "skills_now": []string{"interview-prep"}, "skills_later": []string{},
		"saved": "debrief", "job_id": jobID,
		"instruction": "The debrief was appended. The server stores no score.",
	}
}

func (s *Server) saveDraft(c *gin.Context, grant agentflow.Grant, jobID, text string) gin.H {
	text = strings.TrimSpace(text)
	if jobID == "" {
		pack := s.buildPrep(c, grant.AccountID, "pack", "")
		jobID = pack.JobID
	}
	if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) {
		prep.Draft = text
		prep.SendAuthorized = false
	}); err != nil {
		return gin.H{"error": err.Error()}
	}
	return gin.H{
		"specific": true, "enter_loop": false, "skills_now": []string{"interview-prep"}, "skills_later": []string{},
		"saved": "draft", "job_id": jobID, "draft": text,
		"instruction": "The latest unsent draft replaced the previous body. Authorize the send before the mailbox delivers it. Email must attach the resume PDF.",
	}
}

func sendAuthRequest(norm string) bool {
	switch norm {
	case "send the draft", "send it", "send this", "send the email", "send now", "please send":
		return true
	default:
		return false
	}
}

func (s *Server) authorizeSend(c *gin.Context, grant agentflow.Grant, jobID string) gin.H {
	if jobID == "" {
		return gin.H{
			"specific": true, "enter_loop": false, "sent": false, "authorized": false,
			"instruction": "Ask which job before sending. Do not deliver the draft.",
		}
	}
	profile := s.loadGateProfile(c, grant.AccountID)
	field, remaining := profile.nextMissing(agentflow.LaneOutreach)
	if field != "" {
		out := gin.H{
			"specific": true, "enter_loop": false, "sent": false, "authorized": false,
			"job_id": jobID, "missing_field": field, "remaining_after": remaining,
			"question":    fieldQuestion(field, remaining),
			"instruction": "Do not send. The outreach gate refuses until this field is saved. The draft stays unsent. Ask the field, save it, then authorize the send again. Email must attach the resume PDF.",
		}
		if field == "resume" {
			out["upload_url"] = s.mintResumeUpload(c, grant.AccountID)
		}
		return out
	}
	if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) {
		prep.SendAuthorized = true
	}); err != nil {
		return gin.H{"error": err.Error(), "sent": false, "authorized": false, "instruction": "The send was not authorized. Do not deliver the draft."}
	}
	return gin.H{
		"specific": true, "enter_loop": false, "authorized": true, "sent": false, "job_id": jobID,
		"attach":      "resume",
		"instruction": "The outreach send is authorized. Send from the connected mailbox now. Attach the resume PDF on email. Then say sent. Do not send before this authorization, and do not send email without the PDF.",
	}
}

func (s *Server) finishSend(c *gin.Context, grant agentflow.Grant, jobID string, ok bool) gin.H {
	if !ok {
		return gin.H{
			"specific": true, "enter_loop": false, "sent": false, "job_id": jobID,
			"instruction": "The send failed. The unsent draft stays on the job.",
		}
	}
	job, err := s.DB.Job(c.Request.Context(), grant.AccountID, jobID)
	if err != nil {
		return gin.H{"error": "job not found", "sent": false, "authorized": false, "instruction": "The send was not logged. The draft stays unsent."}
	}
	if !readPrep(job).SendAuthorized {
		return gin.H{
			"specific": true, "enter_loop": false, "sent": false, "authorized": false, "job_id": jobID,
			"instruction": "This send was not authorized. Do not record it. Authorize the send before the mailbox delivers it. The draft stays unsent.",
		}
	}
	var body string
	if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) {
		body = prep.Draft
		prep.Draft = ""
		prep.SendAuthorized = false
	}); err != nil {
		return gin.H{"error": err.Error(), "sent": false, "instruction": "The send was not logged. The draft stays unsent."}
	}
	_, _ = s.DB.AddEvent(c.Request.Context(), store.Event{
		AccountID: grant.AccountID, TS: now(), JobID: jobID, ActorRole: "outreach", Actor: "mcp",
		Action: "outreach.send", Note: clipText(body, 240),
	})
	s.logTouch(c, grant.AccountID, jobID, body)
	return gin.H{
		"specific": true, "enter_loop": false, "sent": true, "job_id": jobID,
		"instruction": "The send was logged and the unsent draft was cleared.",
	}
}

func (s *Server) logTouch(c *gin.Context, accountID, jobID, body string) {
	people, err := s.DB.ListPeople(c.Request.Context(), accountID, "", jobID)
	if err != nil || len(people) == 0 {
		return
	}
	person := people[0]
	var touches []any
	_ = json.Unmarshal(person.Touches, &touches)
	touches = append(touches, map[string]string{"at": now(), "channel": "email", "note": clipText(body, 160)})
	person.Touches = mustJSON(touches)
	person.UpdatedAt = now()
	_ = s.DB.SavePerson(c.Request.Context(), person)
}

func clipText(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= n {
		return text
	}
	if n < 4 {
		return text[:n]
	}
	return text[:n-3] + "..."
}

func (s *Server) toolSavePrep(c *gin.Context, grant agentflow.Grant, args map[string]any) (gin.H, error) {
	jobID := strAny(args["job_id"])
	if round := strAny(args["round"]); round != "" {
		canon := canonRound(round)
		if canon == "" {
			return nil, errString("round is screen, onsite, or later")
		}
		if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) { prep.Round = canon }); err != nil {
			return nil, err
		}
	}
	if text := strAny(args["debrief"]); text != "" {
		if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) {
			prep.Debriefs = append(prep.Debriefs, text)
		}); err != nil {
			return nil, err
		}
	}
	if _, ok := args["draft"]; ok {
		if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) {
			prep.Draft = strAny(args["draft"])
			prep.SendAuthorized = false
		}); err != nil {
			return nil, err
		}
	}
	if terms := strAny(args["offer_terms"]); terms != "" {
		if err := s.writePrep(c, grant.AccountID, jobID, func(prep *storedPrep) { prep.Offer = terms }); err != nil {
			return nil, err
		}
	}
	switch strAny(args["send"]) {
	case "authorize":
		return s.authorizeSend(c, grant, jobID), nil
	case "success", "sent":
		return s.finishSend(c, grant, jobID, true), nil
	case "failed":
		return s.finishSend(c, grant, jobID, false), nil
	}
	return gin.H{"job_id": jobID, "prep": s.packForJob(c, grant.AccountID, jobID, "pack")}, nil
}

func (s *Server) attachPrepSkill(c *gin.Context, grant agentflow.Grant, payload gin.H) gin.H {
	state := s.loadAsk(c, grant.AccountID)
	mode := firstText(state.PrepMode, "pack")
	jobID := state.PrepJob
	var pack prepPack
	if jobID != "" {
		pack = s.packForJob(c, grant.AccountID, jobID, mode)
	} else {
		pack = s.buildPrep(c, grant.AccountID, mode, "")
	}
	payload["prep"] = pack
	body := strAny(payload["body"])
	if !strings.Contains(body, "at most six") {
		payload["body"] = strings.TrimSpace(body + "\n\n" + interviewPrepSkill)
	}
	return payload
}
