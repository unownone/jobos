package agentflow

import "strings"

// BriefJob is the slice of a job the opening brief and the end nudge need.
type BriefJob struct {
	ID        string
	Company   string
	Title     string
	Status    string
	UpdatedAt string
	Stopped   bool
	Blocker   string
}

// BriefRow is one named needs-you job.
type BriefRow struct {
	JobID   string `json:"job_id"`
	Company string `json:"company"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Step    string `json:"step"`
}

// OpeningBrief is the short get_started summary. The full board stays on list_jobs.
type OpeningBrief struct {
	InMotion    int        `json:"in_motion"`
	NeedsYou    int        `json:"needs_you"`
	Waiting     int        `json:"waiting"`
	Passed      int        `json:"passed"`
	Closed      int        `json:"closed"`
	Paused      int        `json:"paused"`
	Rows        []BriefRow `json:"rows"`
	Omitted     int        `json:"omitted"`
	RunningLine string     `json:"running_line,omitempty"`
}

// SpokenNudge is the end-of-loop nudge the agent speaks, in order, and does not start.
type SpokenNudge struct {
	Lane        string    `json:"lane"`
	Prompt      string    `json:"prompt"`
	Instruction string    `json:"instruction"`
	Speak       []string  `json:"speak"`
	NeedsYou    *BriefRow `json:"needs_you,omitempty"`
	Blocker     string    `json:"blocker,omitempty"`
}

// RunningLoopLine is one running loop the brief can name.
type RunningLoopLine struct {
	Lane   string
	Status string
}

const namedRowCap = 5

// BuildBrief groups jobs and names at most five needs-you rows.
func BuildBrief(jobs []BriefJob, running []RunningLoopLine) OpeningBrief {
	var brief OpeningBrief
	var needs []BriefJob
	for _, job := range jobs {
		if job.Stopped {
			brief.Paused++
			continue
		}
		switch job.Status {
		case "discovered", "enriching", "shortlisted", "apply_ready", "applying", "applied", "outreach_ready", "outreaching":
			brief.InMotion++
		case "apply_blocked", "chatting", "interview", "offer":
			brief.NeedsYou++
			needs = append(needs, job)
		case "waiting":
			brief.Waiting++
		case "skipped":
			brief.Passed++
		case "rejected", "closed_rejected", "closed_withdrawn", "closed_expired":
			brief.Closed++
		}
	}
	ordered := orderNeedsYou(needs)
	limit := namedRowCap
	if len(ordered) < limit {
		limit = len(ordered)
	}
	for _, job := range ordered[:limit] {
		brief.Rows = append(brief.Rows, rowFor(job))
	}
	if brief.Rows == nil {
		brief.Rows = []BriefRow{}
	}
	brief.Omitted = len(ordered) - limit
	brief.RunningLine = runningLine(running)
	return brief
}

func orderNeedsYou(jobs []BriefJob) []BriefJob {
	bands := []string{"offer", "interview", "apply_blocked", "chatting"}
	var out []BriefJob
	for _, band := range bands {
		var group []BriefJob
		for _, job := range jobs {
			if job.Status == band {
				group = append(group, job)
			}
		}
		sortNewest(group)
		out = append(out, group...)
	}
	return out
}

func sortNewest(jobs []BriefJob) {
	for i := 1; i < len(jobs); i++ {
		item := jobs[i]
		j := i
		for j > 0 && jobs[j-1].UpdatedAt < item.UpdatedAt {
			jobs[j] = jobs[j-1]
			j--
		}
		jobs[j] = item
	}
}

func rowFor(job BriefJob) BriefRow {
	return BriefRow{
		JobID: job.ID, Company: job.Company, Title: job.Title, Status: job.Status, Step: defaultStep(job),
	}
}

func defaultStep(job BriefJob) string {
	switch job.Status {
	case "apply_blocked":
		return "Clear the blocker already written on the job"
	case "chatting":
		return "Draft the next message in that conversation"
	case "interview":
		return "Prep this round"
	case "offer":
		return "Walk through the terms stored on the job. If none are stored, ask the person to paste the offer"
	default:
		return ""
	}
}

func runningLine(running []RunningLoopLine) string {
	if len(running) == 0 {
		return ""
	}
	parts := make([]string, 0, len(running))
	for _, loop := range running {
		lane := strings.TrimSpace(loop.Lane)
		if lane == "" {
			continue
		}
		status := strings.TrimSpace(loop.Status)
		if status == "" {
			status = "running"
		}
		parts = append(parts, lane+" is "+status)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ". ") + "."
}

// TopNeedsYou is the first named row, or nil when nothing needs the person.
func TopNeedsYou(jobs []BriefJob) *BriefRow {
	ordered := orderNeedsYou(activeNeeds(jobs))
	if len(ordered) == 0 {
		return nil
	}
	row := rowFor(ordered[0])
	return &row
}

func activeNeeds(jobs []BriefJob) []BriefJob {
	var out []BriefJob
	for _, job := range jobs {
		if job.Stopped {
			continue
		}
		switch job.Status {
		case "apply_blocked", "chatting", "interview", "offer":
			out = append(out, job)
		}
	}
	return out
}

// SpeakNudge puts a needs-you sentence ahead of the lane nudge.
// When the loop is blocked on that same job, one sentence names the stored blocker.
func SpeakNudge(base LoopNudge, top *BriefRow, blocked bool, blocker string, sameJob bool) SpokenNudge {
	wait := " Do not start either step until the human agrees."
	if top == nil {
		return SpokenNudge{
			Lane: base.Lane, Prompt: base.Prompt, Instruction: base.Instruction,
			Speak: []string{base.Prompt},
		}
	}
	if blocked && sameJob {
		text := blockerSentence(*top, blocker)
		return SpokenNudge{
			Lane: base.Lane, Prompt: text, Blocker: strings.TrimSpace(blocker),
			NeedsYou:    top,
			Speak:       []string{text},
			Instruction: "Speak this one sentence. It names the stored blocker. Start nothing until the human agrees.",
		}
	}
	first := needsSentence(*top)
	second := base.Prompt
	speak := []string{first, second}
	return SpokenNudge{
		Lane: base.Lane, Prompt: first + " " + second, NeedsYou: top,
		Speak:       speak,
		Instruction: "Speak these sentences in order. " + first + " " + second + wait,
	}
}

func needsSentence(row BriefRow) string {
	name := strings.TrimSpace(row.Company + " " + row.Title)
	if name == "" {
		name = row.JobID
	}
	return name + " (" + row.Status + "): " + row.Step + "."
}

func blockerSentence(row BriefRow, blocker string) string {
	name := strings.TrimSpace(row.Company + " " + row.Title)
	if name == "" {
		name = row.JobID
	}
	blocker = strings.TrimSpace(blocker)
	if blocker == "" {
		blocker = "the blocker written on the job"
	}
	return name + " is blocked: " + blocker + "."
}
