package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) memoryGraph(c *gin.Context) {
	p := principalFrom(c)
	items, err := s.DB.ListMemory(c.Request.Context(), p.AccountID, "")
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	jobs, _, _, err := s.DB.ListJobs(c.Request.Context(), store.JobFilter{AccountID: p.AccountID, Limit: 400})
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	var people []store.Person
	if canReadPeople(p) {
		people, err = s.DB.ListPeople(c.Request.Context(), p.AccountID, "", "")
		if err != nil {
			fail(c, 500, err.Error())
			return
		}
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
	jobIDs := map[string]store.Job{}
	for _, job := range jobs {
		jobIDs[job.ID] = job
		nodes = append(nodes, gin.H{"id": "job:" + job.ID, "type": "job", "label": job.Company + " · " + job.Title, "company": job.Company, "status": job.Status, "ats": job.ATS})
	}
	personIDs := map[string]store.Person{}
	companyPeople := map[string]int{}
	for _, person := range people {
		personIDs[person.ID] = person
		key := strings.ToLower(strings.TrimSpace(person.Company))
		if key != "" && companyPeople[key] >= 8 {
			continue
		}
		if key != "" {
			companyPeople[key]++
		}
		nodes = append(nodes, gin.H{"id": "person:" + person.ID, "type": "person", "label": person.Name, "company": person.Company, "title": person.Title})
		if person.JobID != "" {
			addEdge("person:"+person.ID, "job:"+person.JobID, "role")
		}
	}
	memByJob := map[string][]string{}
	memByCompanyTag := map[string][]string{}
	for _, item := range items {
		if !canReadPod(p, item.Pod) {
			continue
		}
		id := "memory:" + item.ID
		nodes = append(nodes, gin.H{"id": id, "type": "memory", "label": item.Title, "kind": item.Kind, "pod": item.Pod, "company": item.Company, "importance": item.Importance, "body": item.Body})
		if item.JobID != "" {
			addEdge(id, "job:"+item.JobID, "about")
			memByJob[item.JobID] = append(memByJob[item.JobID], id)
		}
		if item.PersonID != "" && canReadPeople(p) {
			addEdge(id, "person:"+item.PersonID, "about")
		}
		company := strings.ToLower(strings.TrimSpace(item.Company))
		if company != "" {
			for _, job := range jobs {
				if strings.EqualFold(job.Company, item.Company) {
					addEdge(id, "job:"+job.ID, "company")
				}
			}
			n := 0
			for _, person := range people {
				if !strings.EqualFold(person.Company, item.Company) {
					continue
				}
				addEdge(id, "person:"+person.ID, "company")
				n++
				if n >= 8 {
					break
				}
			}
		}
		var tags []string
		_ = json.Unmarshal(item.Tags, &tags)
		for _, tag := range tags {
			key := company + "\x00" + strings.ToLower(tag)
			memByCompanyTag[key] = append(memByCompanyTag[key], id)
		}
	}
	for _, ids := range memByJob {
		for i := 0; i < len(ids) && i < 12; i++ {
			for j := i + 1; j < len(ids) && j < 12; j++ {
				addEdge(ids[i], ids[j], "same_job")
			}
		}
	}
	for _, ids := range memByCompanyTag {
		for i := 0; i < len(ids) && i < 12; i++ {
			for j := i + 1; j < len(ids) && j < 12; j++ {
				addEdge(ids[i], ids[j], "same_tag")
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"nodes": nodes, "edges": edges})
}
