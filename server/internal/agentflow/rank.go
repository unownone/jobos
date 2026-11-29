package agentflow

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

type MemoryFact struct {
	ID         string
	Title      string
	Body       string
	Kind       string
	Pod        string
	JobID      string
	Company    string
	PersonID   string
	Importance string
	Pinned     bool
	Tags       []string
	CreatedAt  string
}

type RankedFact struct {
	MemoryFact
	Score int `json:"score"`
}

func RankMemory(facts []MemoryFact, jobID, company, lane string) []RankedFact {
	now := time.Now().UTC()
	laneTags := map[string][]string{
		LaneFind:     {"source", "research", "find", "discovery"},
		LaneApply:    {"apply", "application"},
		LaneOutreach: {"outreach"},
	}
	wantTags := laneTags[NormalizeLane(lane)]
	company = strings.ToLower(strings.TrimSpace(company))
	var ranked []RankedFact
	for _, fact := range facts {
		score := 0
		if fact.Pinned {
			score += 40
		}
		imp, _ := strconv.Atoi(fact.Importance)
		if imp < 1 {
			imp = 2
		}
		score += imp * 15
		if stamp, err := time.Parse(time.RFC3339, fact.CreatedAt); err == nil {
			age := now.Sub(stamp)
			if age < 24*time.Hour {
				score += 20
			} else if age < 7*24*time.Hour {
				score += 10
			}
		}
		if jobID != "" && fact.JobID == jobID {
			score += 25
		}
		if company != "" && strings.ToLower(fact.Company) == company {
			score += 15
		}
		for _, tag := range fact.Tags {
			for _, want := range wantTags {
				if strings.EqualFold(tag, want) {
					score += 10
				}
			}
		}
		ranked = append(ranked, RankedFact{MemoryFact: fact, Score: score})
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Score > ranked[j].Score })
	if len(ranked) > 8 {
		ranked = ranked[:8]
	}
	return ranked
}

func ShareNowHint(lane string) string {
	switch NormalizeLane(lane) {
	case LaneFind:
		return "Write a company_note, search_coverage, or portal_quirk another agent would otherwise rediscover. Tag it. Include company and job_id when you have them."
	case LaneApply:
		return "Write the portal_quirk, blocker, or new_apply_flow you just learned. Tag new_apply_flow only for a flow no skill covers yet."
	case LaneOutreach:
		return "Write a person_hint or company_note for the hiring manager. Include person_id and job_id."
	default:
		return "Write the key fact this step taught. Skip only if nothing new."
	}
}
