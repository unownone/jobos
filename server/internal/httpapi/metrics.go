package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) metrics(c *gin.Context) {
	p := principalFrom(c)
	payload, err := s.metricsPayload(c, p)
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	rev := s.currentRev(p.AccountID)
	etag := etagFor(rev)
	if version := s.boardCacheVersion(c, p.AccountID); version != "" {
		etag = etag[:len(etag)-1] + version + ":" + s.RT.Epoch() + `"`
	}
	cacheMetrics(c, etag)
	if match := c.GetHeader("If-None-Match"); match != "" && match == etag {
		c.Status(http.StatusNotModified)
		return
	}
	writeJSON(c, http.StatusOK, payload)
}

func (s *Server) metricsPayload(c *gin.Context, p principal) (gin.H, error) {
	key := "metrics:" + p.AccountID + s.boardCacheVersion(c, p.AccountID)
	if raw, ok, _ := s.Cache.Get(c.Request.Context(), key); ok {
		var hit gin.H
		if json.Unmarshal(raw, &hit) == nil {
			s.attachLiveAgents(p.AccountID, hit)
			return hit, nil
		}
	}
	counts, err := s.DB.AccountCounts(c.Request.Context(), p.AccountID)
	if err != nil {
		return nil, err
	}
	if counts.JobsByStatus == nil {
		counts.JobsByStatus = map[string]int{}
	}
	body := gin.H{
		"generated_at": now(), "revision_epoch": s.RT.Epoch(),
		"revision": s.currentRev(p.AccountID),
		"jobs": gin.H{
			"total":     counts.JobsTotal,
			"stopped":   counts.JobsStopped,
			"by_status": counts.JobsByStatus,
		},
		"queue": gin.H{
			"open":    counts.QueueOpen,
			"claimed": counts.QueueClaimed,
		},
		"registry": gin.H{
			"skills": counts.Skills,
			"mcps":   counts.MCPs,
		},
		"memory": gin.H{
			"items": counts.Memory,
		},
	}
	if raw, err := json.Marshal(body); err == nil {
		_ = s.Cache.Set(c.Request.Context(), key, raw, metricsCacheTTL)
	}
	s.attachLiveAgents(p.AccountID, body)
	return body, nil
}

func (s *Server) attachLiveAgents(accountID string, body gin.H) {
	live := s.flow().LiveStatus(accountID)
	body["agents"] = gin.H{
		"connections": live["connections"],
		"working":     live["working"],
		"grants":      live["grants"],
	}
}

func statusCounts(v any) map[string]int {
	out := map[string]int{}
	switch t := v.(type) {
	case map[string]int:
		return t
	case gin.H:
		return statusCounts(map[string]any(t))
	case map[string]any:
		for k, val := range t {
			switch n := val.(type) {
			case float64:
				out[k] = int(n)
			case int:
				out[k] = n
			case json.Number:
				i, _ := n.Int64()
				out[k] = int(i)
			}
		}
	}
	return out
}

func (s *Server) dashboard(c *gin.Context) {
	p := principalFrom(c)
	cacheLive(c)
	payload, err := s.metricsPayload(c, p)
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	counts := map[string]int{}
	if jobs, ok := payload["jobs"].(gin.H); ok {
		counts = statusCounts(jobs["by_status"])
	} else if jobs, ok := payload["jobs"].(map[string]any); ok {
		counts = statusCounts(jobs["by_status"])
	}
	agents, _ := payload["agents"].(gin.H)
	if agents == nil {
		if raw, ok := payload["agents"].(map[string]any); ok {
			agents = gin.H(raw)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"counts": counts, "candidate_onboarded": s.onboarded(c, p.AccountID),
		"cache": s.Cache.Name(), "blob": s.Blobs.Name(),
		"connections": agents["connections"], "working": agents["working"], "grants": agents["grants"],
	})
}
