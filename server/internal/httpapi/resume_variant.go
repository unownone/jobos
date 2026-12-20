package httpapi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

func postingHash(j store.Job) string {
	return digestOf([]string{j.ID, j.Company, j.Title, j.URL, j.ApplyURL, j.Description, j.Expectations})
}
func resumeOrigin() string {
	origin := strings.TrimRight(strings.TrimSpace(os.Getenv("RESUME_AI_ORIGIN")), "/")
	if origin == "" {
		return "https://resumes.ikr.one"
	}
	return origin
}
func resumeArtifact(p principal, job, digest string) string {
	return "tailored-" + resumeHash([]byte(p.UserID+"\x00"+job+"\x00"+digest)) + ".pdf"
}

func (s *Server) resumeVariant(c *gin.Context, p principal, prefs *resumePreferences, a gin.H) (gin.H, error) {
	ctx := c.Request.Context()
	key, action := strAny(a["job_id"]), strAny(a["action"])
	base := prefs.Base
	v := prefs.Variants[key]
	var job store.Job
	var err error
	if key != "" {
		job, err = s.DB.Job(ctx, p.AccountID, key)
		if err != nil {
			return nil, errors.New("job unavailable")
		}
		if v != nil && v.Posting != postingHash(job) {
			v = nil
		}
	} else {
		if action != "review" && action != "upload" && action != "status" {
			return nil, errors.New("job_id required")
		}
		if v == nil {
			v = &jobResume{draftHead: base.draftHead, State: "draft"}
			prefs.Variants[key] = v
		}
	}
	save := func() error { return s.saveResumePrefs(ctx, p, *prefs, action, key) }
	result := func() gin.H {
		if v == nil {
			return gin.H{"state": "none"}
		}
		if v.State == "original" {
			return gin.H{"state": "original", "digest": v.Digest}
		}
		return gin.H{"editor_url": resumeOrigin() + "/resumes/" + url.PathEscape(v.ID), "verified": v.Verified, "state": v.State, "id": v.ID, "revision": v.Revision, "digest": v.Digest, "name": v.Name}
	}
	if action == "original" {
		obj, err := s.Blobs.Get(ctx, p.AccountID, resumeKey)
		if err != nil {
			return nil, errors.New("upload an original PDF first")
		}
		v = &jobResume{Posting: postingHash(job), State: "original", Digest: resumeHash(obj.Content)}
		prefs.Variants[key] = v
		return result(), save()
	}
	if action == "status" && (v == nil || v.State == "original") {
		return result(), nil
	}
	if base.Mode == "pdf" && key != "" {
		return nil, errors.New("tailoring disabled")
	}
	if action == "prepare" && v != nil && v.State != "original" {
		return result(), nil
	}
	if action == "prepare" && p.Auth != "session" {
		if base.Mode != "auto" || approvedKind(job, "submit") == "" || !s.resumeClaim(c, p, key, "apply.ready") {
			return gin.H{"confirmation_required": true, "url": s.publicURL(c) + "/", "job_id": key}, nil
		}
	}
	if action != "prepare" && (v == nil || v.ID == "") {
		return nil, errors.New("prepare this job first")
	}
	var ws resumeWorkspace
	if err = s.resumeTool(ctx, p, "workspace", gin.H{}, &ws); err != nil {
		return nil, err
	}
	var baseRev int
	var current draftHead
	var blocks any
	for _, d := range ws.Drafts {
		if d.ID == base.ID {
			baseRev = d.Revision
		}
		if v != nil && d.ID == v.ID {
			current = d.draftHead
			blocks = d.Children
		}
	}
	if baseRev != base.Revision {
		return nil, errors.New("base changed, select its new revision first")
	}
	if action == "prepare" {
		var created resumeWorkspace
		name := []rune(strings.TrimSpace(job.Company + " - " + job.Title))
		if len(name) > 90 {
			name = name[:90]
		}
		if err = s.resumeTool(ctx, p, "draft_fork", gin.H{"id": base.ID, "revision": base.Revision, "name": string(name)}, &created); err != nil {
			return nil, err
		}
		fork, err := newResumeDraft(ws, created)
		if err != nil {
			return nil, err
		}
		v = &jobResume{draftHead: fork, Posting: postingHash(job), State: "draft"}
		prefs.Variants[key] = v
		return result(), save()
	}
	if current.ID == "" {
		return nil, errors.New("draft unavailable")
	}
	if current.Revision != v.Revision {
		*v = jobResume{draftHead: current, Posting: v.Posting, State: "draft"}
		if err = save(); err != nil {
			return nil, err
		}
		if action != "status" {
			return nil, errors.New("draft changed, review again")
		}
	}
	switch action {
	case "status":
		return result(), nil
	case "blocks":
		out := result()
		out["children"] = blocks
		return out, nil
	case "compare", "propose":
		var out gin.H
		if action == "compare" {
			var changes []gin.H
			err = s.resumeTool(ctx, p, "draft_compare", gin.H{"id": base.ID, "revision": base.Revision, "sourceId": v.ID, "sourceRevision": v.Revision}, &changes)
			out = gin.H{"changes": changes}
		} else {
			prefix := fmt.Sprintf("resume-ai:v1:draft:%s:%d:", v.ID, v.Revision)
			if !strings.HasPrefix(strAny(a["reference"]), prefix) || v.State != "draft" {
				return nil, errors.New("use a block reference from the current job fork")
			}
			err = s.resumeTool(ctx, p, "block_propose", gin.H{"reference": a["reference"], "instruction": a["instruction"], "edits": a["edits"]}, &out)
		}
		return out, err
	case "review":
		if len(os.Getenv("JOBOS_RESUME_TRANSFER_SECRET")) < 32 {
			return nil, errors.New("private PDF transfer is not configured")
		}
		v.Transfer = random(24)
		v.Nonce = random(24)
		v.Expiry = time.Now().Add(10 * time.Minute).Unix()
		out := result()
		out["transfer"] = v.Transfer
		out["nonce"] = v.Nonce
		out["url"] = fmt.Sprintf("%s/resumes/%s/revisions/%d#jobos=%s&transfer=%s", resumeOrigin(), url.PathEscape(v.ID), v.Revision, url.QueryEscape(strings.TrimRight(s.publicURL(c), "/")), v.Transfer)
		return out, save()
	case "upload":
		manual := a["receipt"] == nil
		if manual {
			revision, _ := asInt(a["revision"])
			if key == "" || a["id"] != v.ID || revision != v.Revision {
				return nil, errors.New("select current job revision for manual upload")
			}
		} else if v.Transfer == "" || v.Expiry <= time.Now().Unix() {
			return nil, errors.New("restart expired transfer")
		}
		data, err := base64.StdEncoding.DecodeString(strAny(a["base64"]))
		if err != nil || resumePDF(data) != "" {
			return nil, errors.New("invalid PDF")
		}
		digest := resumeHash(data)
		if !manual {
			if err = verifyResumeReceipt(strAny(a["receipt"]), resumeOrigin(), strings.TrimRight(s.publicURL(c), "/"), prefs.Subject, v.Transfer, v.Nonce, v.ID, v.Revision, digest); err != nil {
				return nil, err
			}
		}
		v.Verified = !manual
		v.Transfer = ""
		v.Nonce = ""
		v.Expiry = 0
		file := resumeArtifact(p, key, digest)
		if key == "" {
			file = resumeKey
		}
		if err = s.Blobs.Put(ctx, p.AccountID, file, data, "application/pdf", "resume-ai.pdf"); err != nil {
			return nil, err
		}
		v.Digest = digest
		v.State = "ready"
		if key == "" {
			prefs.Consent = ""
		}
		return result(), save()
	case "approve":
		if v.State != "ready" || v.Digest == "" || a["digest"] != v.Digest {
			return nil, errors.New("review the current PDF before approving")
		}
		v.State = "approved"
		v.Transfer = ""
		v.Nonce = ""
		return result(), save()
	default:
		return nil, errors.New("unknown variant action")
	}
}

func (s *Server) resumeClaim(c *gin.Context, p principal, key, kind string) bool {
	rows, err := s.DB.ListQueueForJobs(c.Request.Context(), p.AccountID, []string{key})
	if err != nil {
		return false
	}
	for _, q := range rows {
		if q.Kind == kind && q.Status == "claimed" && q.LeaseUntil > now() && q.ClaimedBy != "" && (q.ClaimedBy == p.SessionID || q.ClaimedBy == p.UserID) {
			return true
		}
	}
	return false
}

func (s *Server) resumeAttachment(c *gin.Context, p principal, key string) (string, string, error) {
	ctx := c.Request.Context()
	if p.Role != "admin" {
		kind := map[string]string{"apply": "apply.ready", "outreach": "outreach.ready"}[p.Role]
		if kind == "" || !s.resumeClaim(c, p, key, kind) {
			return "", "", errors.New("assigned packet required")
		}
		owners, err := s.DB.ListUsers(ctx, p.AccountID, "admin", "")
		if err != nil || len(owners) != 1 || owners[0].DisabledAt != "" {
			return "", "", errors.New("candidate owner required")
		}
		p = principalFromUser(owners[0], "mcp", "")
	}
	prefs, err := s.resumePrefs(ctx, p)
	if err != nil {
		return "", "", err
	}
	if prefs.Base == nil || prefs.Base.Mode == "pdf" {
		return resumeKey, "", nil
	}
	v := prefs.Variants[key]
	j, err := s.DB.Job(ctx, p.AccountID, key)
	if err != nil || v == nil || v.Posting != postingHash(j) {
		return "", "", errors.New("select a PDF for this job")
	}
	if v.State == "original" {
		obj, err := s.Blobs.Get(ctx, p.AccountID, resumeKey)
		if err != nil || resumeHash(obj.Content) != v.Digest {
			return "", "", errors.New("original changed, confirm again")
		}
		return resumeKey, v.Digest, nil
	}
	if v.State != "approved" {
		return "", "", errors.New("job PDF approval required")
	}
	link, err := s.resumeLinkStatus(ctx, p)
	if err != nil || !link.Linked || link.Subject != prefs.Subject || link.LinkID != prefs.LinkID {
		return "", "", errors.New("reconnect Resume-AI")
	}
	var ws resumeWorkspace
	if err = s.resumeTool(ctx, p, "workspace", gin.H{}, &ws); err != nil {
		return "", "", err
	}
	baseOK, forkOK := false, false
	for _, d := range ws.Drafts {
		if d.ID == prefs.Base.ID && d.Revision == prefs.Base.Revision {
			baseOK = true
		}
		if d.ID == v.ID && d.Revision == v.Revision {
			forkOK = true
		}
	}
	if !baseOK || !forkOK {
		return "", "", errors.New("resume revision changed, review again")
	}
	return resumeArtifact(p, key, v.Digest), v.Digest, nil
}
func (s *Server) resumePreviewPDF(c *gin.Context) {
	p := principalFrom(c)
	key := c.Query("job_id")
	if p.Auth != "session" || p.Role != "admin" || key == "" {
		fail(c, 403, "candidate owner required")
		return
	}
	prefs, err := s.resumePrefs(c.Request.Context(), p)
	v := prefs.Variants[key]
	if err != nil || v == nil || (v.State != "ready" && v.State != "approved") {
		fail(c, 404, "no job PDF")
		return
	}
	obj, err := s.Blobs.Get(c.Request.Context(), p.AccountID, resumeArtifact(p, key, v.Digest))
	if err != nil || resumeHash(obj.Content) != v.Digest {
		fail(c, 409, "PDF unavailable")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", "inline; filename=resume.pdf")
	c.Data(200, "application/pdf", obj.Content)
}
