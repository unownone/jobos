package agentflow

import "testing"

func TestRankMemoryPrefersJobAndCompany(t *testing.T) {
	facts := []MemoryFact{
		{ID: "a", Title: "old source", Body: "x", JobID: "other", Company: "Zed", Importance: "1", CreatedAt: "2020-01-01T00:00:00Z"},
		{ID: "b", Title: "this job", Body: "y", JobID: "job-1", Company: "Acme", Importance: "2", Tags: []string{"apply"}},
	}
	ranked := RankMemory(facts, "job-1", "Acme", "apply")
	if len(ranked) == 0 || ranked[0].ID != "b" {
		t.Fatalf("%#v", ranked)
	}
}
