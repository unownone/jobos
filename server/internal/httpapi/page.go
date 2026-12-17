package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/store"
)

const (
	pageSizeDefault = 10
	pageSizeMax     = 10
	listCacheTTL    = 10 * time.Second
	metricsCacheTTL = 5 * time.Second
)

func pageLimit(c *gin.Context) int {
	n := pageSizeDefault
	if v := c.Query("limit"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			n = parsed
		}
	}
	if n > pageSizeMax {
		n = pageSizeMax
	}
	return n
}

func pageOffset(c *gin.Context) int {
	n, err := strconv.Atoi(c.Query("offset"))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func listView(c *gin.Context, fallback string) string {
	v := strings.ToLower(strings.TrimSpace(c.Query("view")))
	if v == "" {
		return fallback
	}
	return v
}

func cacheLive(c *gin.Context) {
	c.Header("Cache-Control", "private, no-cache")
}

func cacheMetrics(c *gin.Context, etag string) {
	c.Header("Cache-Control", "private, max-age=0, must-revalidate")
	if etag != "" {
		c.Header("ETag", etag)
	}
}

func cacheDetail(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
}

func (s *Server) bumpRev(accountID string) int64 {
	for {
		cur, _ := s.revs.LoadOrStore(accountID, int64(1))
		old := cur.(int64)
		next := old + 1
		if s.revs.CompareAndSwap(accountID, old, next) {
			return next
		}
	}
}

func (s *Server) currentRev(accountID string) int64 {
	cur, _ := s.revs.LoadOrStore(accountID, int64(1))
	return cur.(int64)
}

func etagFor(rev int64) string {
	return `"` + strconv.FormatInt(rev, 10) + `"`
}

func jobCard(j store.Job) store.Job {
	return store.Job{
		AccountID: j.AccountID,
		Tags:      j.Tags,
		ID:        j.ID,
		Company:   j.Company,
		Title:     j.Title,
		Location:  j.Location,
		Remote:    j.Remote,
		URL:       j.URL,
		ApplyURL:  j.ApplyURL,
		ApplyKind: j.ApplyKind,
		ATS:       j.ATS,
		Status:    j.Status,
		Score:     j.Score,
		Pay:       j.Pay,
		PostedAt:  j.PostedAt, ExpiresAt: j.ExpiresAt, ExpirySource: j.ExpirySource, Freshness: j.Freshness,
		Notes:      j.Notes,
		Rejection:  j.Rejection,
		Stopped:    j.Stopped,
		StopReason: j.StopReason,
		UpdatedAt:  j.UpdatedAt,
		Claim:      j.Claim,
	}
}

func jobCards(jobs []store.Job) []store.Job {
	out := make([]store.Job, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, jobCard(j))
	}
	return out
}

func skillSummary(sk store.Skill) gin.H {
	return gin.H{
		"id": sk.ID, "account_id": sk.AccountID, "slug": sk.Slug, "name": sk.Name, "kind": sk.Kind,
		"role": sk.Role, "tags": sk.Tags, "scope": sk.Scope, "owner_user_id": sk.OwnerID,
		"status": sk.Status, "platform": sk.Platform, "origin": sk.Origin, "version": sk.Version,
		"use_count": sk.UseCount, "last_used_at": sk.LastUsedAt, "created_at": sk.CreatedAt, "updated_at": sk.UpdatedAt,
	}
}

func skillSummaries(rows []store.Skill) []gin.H {
	out := make([]gin.H, 0, len(rows))
	for _, sk := range rows {
		out = append(out, skillSummary(sk))
	}
	return out
}

func mcpSummary(item store.MCP) gin.H {
	return gin.H{
		"account_id": item.AccountID, "id": item.ID, "slug": item.Slug, "name": item.Name,
		"kind": item.Kind, "status": item.Status, "origin": item.Origin,
		"created_at": item.CreatedAt, "updated_at": item.UpdatedAt,
	}
}

func mcpSummaries(rows []store.MCP) []gin.H {
	out := make([]gin.H, 0, len(rows))
	for _, item := range rows {
		out = append(out, mcpSummary(item))
	}
	return out
}

func memorySummary(item store.MemoryItem) gin.H {
	return gin.H{
		"id": item.ID, "account_id": item.AccountID, "pod": item.Pod, "kind": item.Kind,
		"title": item.Title, "job_id": item.JobID, "company": item.Company, "person_id": item.PersonID,
		"pinned": item.Pinned, "updated_at": item.UpdatedAt,
	}
}

func writeJSON(c *gin.Context, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	c.Data(status, "application/json", raw)
}

func (s *Server) cachedJSON(c *gin.Context, key string, ttl time.Duration, build func() (any, error)) {
	if raw, ok, _ := s.Cache.Get(c.Request.Context(), key); ok {
		c.Data(http.StatusOK, "application/json", raw)
		return
	}
	body, err := build()
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	raw, err := json.Marshal(body)
	if err != nil {
		fail(c, 500, err.Error())
		return
	}
	_ = s.Cache.Set(c.Request.Context(), key, raw, ttl)
	c.Data(http.StatusOK, "application/json", raw)
}

// Local revision counters aren't comparable between replicas. Include the
// committed board revision in cache keys even before Firestore has caught up.
func (s *Server) boardCacheVersion(c *gin.Context, accountID string) string {
	if !s.Cfg.FirestoreBoardSync {
		return ""
	}
	if cached, ok := c.Get("boardVersion"); ok {
		return cached.(string)
	}
	pg, ok := s.DB.(*store.Postgres)
	if !ok {
		return ""
	}
	rev, err := pg.BoardRevision(c.Request.Context(), accountID)
	if err != nil {
		return ""
	}
	version := ":" + strconv.FormatInt(rev, 10)
	c.Set("boardVersion", version)
	return version
}
