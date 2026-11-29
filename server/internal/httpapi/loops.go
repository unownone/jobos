package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/agentflow"
)

func (s *Server) listLoopRecipes(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"recipes": []agentflow.Recipe{
			agentflow.ShippedRecipe(agentflow.LaneFind),
			agentflow.ShippedRecipe(agentflow.LaneApply),
			agentflow.ShippedRecipe(agentflow.LaneOutreach),
		},
	})
}
