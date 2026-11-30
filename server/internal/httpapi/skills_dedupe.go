package httpapi

import (
	"strings"

	"github.com/unownone/jobos/server/internal/store"
)

func skillRank(s store.Skill) int {
	platform := s.AccountID == "shared" || s.AccountID == ""
	if !platform && s.Scope == "shared" {
		return 3
	}
	if !platform {
		return 2
	}
	if s.Scope == "shared" {
		return 1
	}
	return 0
}

func preferSkill(a, b store.Skill) bool {
	if skillRank(a) != skillRank(b) {
		return skillRank(a) > skillRank(b)
	}
	if len(a.Body) != len(b.Body) {
		return len(a.Body) > len(b.Body)
	}
	return a.ID < b.ID
}

func dedupeSkills(rows []store.Skill) []store.Skill {
	best := map[string]store.Skill{}
	var order []string
	for _, sk := range rows {
		key := strings.ToLower(strings.TrimSpace(sk.Slug))
		if key == "" {
			key = sk.ID
		}
		if prev, ok := best[key]; ok {
			if preferSkill(sk, prev) {
				best[key] = sk
			}
			continue
		}
		best[key] = sk
		order = append(order, key)
	}
	out := make([]store.Skill, 0, len(order))
	for _, key := range order {
		out = append(out, best[key])
	}
	return out
}
