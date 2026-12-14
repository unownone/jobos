package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) memoryGraph(c *gin.Context) {
	p := principalFrom(c)
	cacheLive(c)
	limit := pageLimit(c)
	offset := pageOffset(c)
	items := s.recallMemory(c, p, "", c.Query("q"), c.Query("job_id"), c.Query("company"), c.Query("kind"), limit, offset, false)
	jobIDs := []string{}
	personIDs := []string{}
	seenJob := map[string]bool{}
	seenPerson := map[string]bool{}
	for _, item := range items {
		if item.JobID != "" && !seenJob[item.JobID] {
			seenJob[item.JobID] = true
			jobIDs = append(jobIDs, item.JobID)
		}
		if item.PersonID != "" && !seenPerson[item.PersonID] {
			seenPerson[item.PersonID] = true
			personIDs = append(personIDs, item.PersonID)
		}
	}
	var people []store.Person
	if canReadPeople(p) {
		for _, id := range personIDs {
			person, err := s.DB.Person(c.Request.Context(), p.AccountID, id)
			if err != nil {
				continue
			}
			people = append(people, person)
			for _, jobID := range append([]string{person.JobID}, person.OtherJobIDs...) {
				if jobID != "" && !seenJob[jobID] {
					jobIDs = append(jobIDs, jobID)
					seenJob[jobID] = true
				}
			}
		}
	}
	var jobs []store.Job
	if len(jobIDs) > 0 {
		listed, _, _, err := s.DB.ListJobs(c.Request.Context(), store.JobFilter{AccountID: p.AccountID, IDs: jobIDs, View: "card", Limit: len(jobIDs)})
		if err != nil {
			fail(c, 500, err.Error())
			return
		}
		jobs = listed
	}
	nodes := []gin.H{}
	edges := []gin.H{}
	seenEdge := map[string]bool{}
	addEdge := func(from, to, kind string) {
		key := from + ">" + to + ">" + kind
		if seenEdge[key] || from == "" || to == "" {
			return
		}
		seenEdge[key] = true
		edges = append(edges, gin.H{"from": from, "to": to, "kind": kind})
	}
	for _, job := range jobs {
		nodes = append(nodes, gin.H{"id": "job:" + job.ID, "type": "job", "label": job.Company + " · " + job.Title, "company": job.Company, "status": job.Status, "ats": job.ATS})
	}
	for _, person := range people {
		nodes = append(nodes, gin.H{"id": "person:" + person.ID, "type": "person", "label": person.Name, "company": person.Company, "title": person.Title})
		for _, jobID := range append([]string{person.JobID}, person.OtherJobIDs...) {
			if jobID != "" {
				addEdge("person:"+person.ID, "job:"+jobID, "role")
			}
		}
	}
	for _, item := range items {
		id := "memory:" + item.ID
		nodes = append(nodes, gin.H{"id": id, "type": "memory", "label": item.Title, "kind": item.Kind, "pod": item.Pod, "company": item.Company, "importance": item.Importance})
		if item.JobID != "" {
			addEdge(id, "job:"+item.JobID, "about")
		}
		if item.PersonID != "" && canReadPeople(p) {
			addEdge(id, "person:"+item.PersonID, "about")
		}
		company := strings.ToLower(strings.TrimSpace(item.Company))
		if company != "" {
			for _, job := range jobs {
				if strings.ToLower(strings.TrimSpace(job.Company)) == company {
					addEdge(id, "job:"+job.ID, "company")
				}
			}
		}
	}
	total := len(items)
	if counts, err := s.DB.AccountCounts(c.Request.Context(), p.AccountID); err == nil {
		total = counts.Memory
	}
	c.JSON(200, gin.H{
		"nodes": nodes, "edges": edges, "count": len(items), "total": total, "limit": limit, "offset": offset,
		"revision": s.currentRev(p.AccountID), "generated_at": now(),
	})
}
