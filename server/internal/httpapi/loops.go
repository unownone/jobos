package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
)

func recipeKey(accountID, lane string) string {
	return "loop_recipe:" + accountID + ":" + lane
}

func (s *Server) recipeFor(c *gin.Context, accountID, lane string) agentflow.Recipe {
	lane = agentflow.NormalizeLane(lane)
	raw, err := s.DB.GetKV(c.Request.Context(), recipeKey(accountID, lane))
	if err == nil && strings.TrimSpace(raw) != "" {
		var rec agentflow.Recipe
		if json.Unmarshal([]byte(raw), &rec) == nil && len(rec.Nodes) > 0 {
			rec.Lane = lane
			rec.ID = lane
			rec.Shipped = false
			return rec
		}
	}
	rec := agentflow.ShippedRecipe(lane)
	rec.Shipped = true
	return rec
}

func (s *Server) listLoopRecipes(c *gin.Context) {
	p := principalFrom(c)
	cacheLive(c)
	lanes := []string{agentflow.LaneFind, agentflow.LaneApply, agentflow.LaneOutreach}
	out := make([]gin.H, 0, len(lanes))
	for _, lane := range lanes {
		rec := s.recipeFor(c, p.AccountID, lane)
		out = append(out, gin.H{
			"id": rec.ID, "lane": rec.Lane, "name": rec.Name, "shipped": rec.Shipped,
			"node_count": len(rec.Nodes), "updated_at": "",
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"recipes": out, "count": len(out), "total": len(out), "limit": pageSizeDefault, "offset": 0,
		"revision": s.currentRev(p.AccountID), "generated_at": now(),
	})
}

func (s *Server) getLoopRecipe(c *gin.Context) {
	p := principalFrom(c)
	cacheDetail(c)
	lane := agentflow.NormalizeLane(c.Param("lane"))
	if lane == "" {
		fail(c, 422, "lane must be find, apply, or outreach")
		return
	}
	c.JSON(http.StatusOK, gin.H{"recipe": s.recipeFor(c, p.AccountID, lane)})
}

func (s *Server) putLoopRecipe(c *gin.Context) {
	p := principalFrom(c)
	if p.Role != "admin" {
		fail(c, 403, "admin only")
		return
	}
	lane := agentflow.NormalizeLane(c.Param("lane"))
	if lane == "" {
		fail(c, 422, "lane must be find, apply, or outreach")
		return
	}
	var rec agentflow.Recipe
	if err := c.BindJSON(&rec); err != nil {
		return
	}
	if rec.Shipped {
		if err := s.DB.PutKV(c.Request.Context(), recipeKey(p.AccountID, lane), "", now()); err != nil {
			fail(c, 500, err.Error())
			return
		}
		s.invalidateLoops(c, p.AccountID)
		c.JSON(http.StatusOK, gin.H{"ok": true, "recipe": s.recipeFor(c, p.AccountID, lane)})
		return
	}
	if len(rec.Nodes) == 0 {
		fail(c, 422, "recipe needs nodes")
		return
	}
	rec.Lane = lane
	rec.ID = lane
	rec.Shipped = false
	raw, err := json.Marshal(rec)
	if err != nil {
		fail(c, 422, "recipe is not valid")
		return
	}
	if err := s.DB.PutKV(c.Request.Context(), recipeKey(p.AccountID, lane), string(raw), now()); err != nil {
		fail(c, 500, err.Error())
		return
	}
	s.invalidateLoops(c, p.AccountID)
	c.JSON(http.StatusOK, gin.H{"ok": true, "recipe": rec})
}
