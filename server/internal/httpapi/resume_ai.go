package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/store"
)

type draftHead struct {
	ID       string `json:"id"`
	Revision int    `json:"revision"`
	Name     string `json:"name"`
}
type resumeBase struct {
	draftHead
	Mode string `json:"mode"`
}
type resumeWorkspace struct {
	Drafts []struct {
		draftHead
		Children json.RawMessage `json:"children"`
	} `json:"drafts"`
	Templates []struct {
		Design json.RawMessage `json:"design"`
	} `json:"templates"`
	Folders []draftHead `json:"folders"`
}
type resumePreferences struct {
	Subject       string
	LinkID        string
	Dismissed     bool
	Consent       string
	ConsentExpiry int64
	Base          *resumeBase
	Variants      map[string]*jobResume
}
type jobResume struct {
	draftHead
	Posting, State, Digest, Transfer, Nonce string
	Verified                                bool
	Expiry                                  int64
}

// Serialize read/modify/write per owner on a single Hub instance.
var resumeStripes [64]sync.Mutex

func resumeHash(data []byte) string     { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func resumePrefsKey(p principal) string { return "resume-ai-" + resumeHash([]byte(p.UserID)) + ".json" }
func (s *Server) clearResumeSource(ctx context.Context, p principal) error {
	return s.Blobs.Delete(ctx, p.AccountID, resumePrefsKey(p))
}
func (s *Server) resumePrefs(ctx context.Context, p principal) (resumePreferences, error) {
	var prefs resumePreferences
	obj, err := s.Blobs.Get(ctx, p.AccountID, resumePrefsKey(p))
	if err == nil {
		err = json.Unmarshal(obj.Content, &prefs)
	}
	if errors.Is(err, blob.ErrNotFound) {
		err = nil
	}
	if prefs.Variants == nil {
		prefs.Variants = map[string]*jobResume{}
	}
	return prefs, err
}
func (s *Server) saveResumePrefs(ctx context.Context, p principal, prefs resumePreferences, action, job string) error {
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	if err = s.Blobs.Put(ctx, p.AccountID, resumePrefsKey(p), data, "application/json", "resume-ai.json"); err != nil {
		return err
	}
	_, err = s.DB.AddEvent(ctx, store.Event{AccountID: p.AccountID, TS: now(), JobID: job, ActorRole: p.Role, Action: "resume_ai." + action, Fields: mustJSON(gin.H{"via": p.Auth})})
	return err
}
func resumeCatalog(name, desc string, actions []string, props gin.H) gin.H {
	if props == nil {
		props = gin.H{}
	}
	props["action"] = gin.H{"type": "string", "enum": actions}
	return gin.H{"name": name, "description": desc, "inputSchema": gin.H{"type": "object", "properties": props, "required": []string{"action"}, "additionalProperties": false}}
}
func (s *Server) resumeAPI(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	p := principalFrom(c)
	if p.Auth != "session" || p.Role != "admin" {
		fail(c, 403, "candidate owner session required")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12<<20)
	var args gin.H
	if c.ShouldBindJSON(&args) != nil {
		fail(c, 400, "invalid resume request")
		return
	}
	name := "resume_source"
	if strings.HasSuffix(c.Request.URL.Path, "/variant") {
		name = "resume_variant"
	}
	result, err := s.resumeAction(c, p, name, args)
	if err != nil {
		fail(c, 409, err.Error())
		return
	}
	c.JSON(200, result)
}
func (s *Server) resumeAction(c *gin.Context, p principal, name string, a gin.H) (gin.H, error) {
	if p.Auth == "mcp" && p.Role == "apply" && (name == "resume_variant" || (name == "resume_source" && a["action"] == "status")) {
		job := strAny(a["job_id"])
		if job == "" || !s.resumeClaim(c, p, job, "apply.ready") {
			return nil, errors.New("assigned application required")
		}
		owners, err := s.DB.ListUsers(c.Request.Context(), p.AccountID, "admin", "")
		if err != nil || len(owners) != 1 || owners[0].DisabledAt != "" {
			return nil, errors.New("candidate owner required")
		}
		session := p.SessionID
		p = principalFromUser(owners[0], "mcp", "")
		p.SessionID = session
	}
	if p.Role != "admin" || p.AccountID == "" || p.UserID == "" {
		return nil, errors.New("candidate owner required")
	}
	ctx := c.Request.Context()
	stripe := &resumeStripes[sha256.Sum256([]byte(p.AccountID))[0]%64]
	stripe.Lock()
	defer stripe.Unlock()
	view, err := s.resumeLinkStatus(ctx, p)
	if err != nil {
		return nil, err
	}
	action := strAny(a["action"])
	home := strings.TrimRight(s.publicURL(c), "/") + "/profile#step4"
	if !view.Enabled && name == "resume_source" && action == "status" {
		return gin.H{"enabled": false, "linked": false}, nil
	}
	if name == "resume_connect" {
		switch action {
		case "status":
			return gin.H{"enabled": view.Enabled, "linked": view.Linked}, nil
		case "start", "disconnect":
			return gin.H{"confirmation_required": true, "url": home}, nil
		default:
			return nil, errors.New("invalid connection action")
		}
	}
	prefs, err := s.resumePrefs(ctx, p)
	if err != nil {
		return nil, err
	}
	if prefs.Subject != "" && (prefs.Subject != view.Subject || prefs.LinkID != view.LinkID) {
		prefs = resumePreferences{Variants: map[string]*jobResume{}}
	}
	prefs.Subject = view.Subject
	prefs.LinkID = view.LinkID
	if p.Auth != "session" {
		switch action {
		case "select", "mode", "consent", "dismiss", "approve", "original", "review", "upload":
			return gin.H{"confirmation_required": true, "url": home, "job_id": a["job_id"]}, nil
		}
	}
	if name == "resume_variant" {
		if !view.Linked || prefs.Base == nil {
			return nil, errors.New("select a linked resume first")
		}
		return s.resumeVariant(c, p, &prefs, a)
	}
	obj, err := s.Blobs.Get(ctx, p.AccountID, resumeKey)
	digest := ""
	if err == nil {
		digest = resumeHash(obj.Content)
	} else if !errors.Is(err, blob.ErrNotFound) {
		return nil, err
	}
	status := func() gin.H {
		result := gin.H{"enabled": view.Enabled, "linked": view.Linked, "dismissed": prefs.Dismissed, "source": prefs.Base, "digest": digest, "consented": digest != "" && digest == prefs.Consent && prefs.ConsentExpiry > time.Now().Unix()}
		if digest != "" {
			result["filename"] = resumeMetadata(obj, s.publicURL(c))["filename"]
		}
		return result
	}
	if action == "status" {
		return status(), nil
	}
	if !view.Enabled || (!view.Linked && action != "dismiss") {
		return nil, errors.New("connect Resume-AI first")
	}
	switch action {
	case "dismiss":
		prefs.Dismissed = true
		prefs.Consent = ""
		if prefs.Base != nil {
			prefs.Base.Mode = "pdf"
		}
	case "consent":
		if digest == "" || digest != a["digest"] {
			return nil, errors.New("PDF changed, confirm the current file")
		}
		prefs.Consent = digest
		prefs.ConsentExpiry = time.Now().Add(30 * time.Minute).Unix()
		prefs.Dismissed = false
	case "list", "select", "import", "stage":
		if (action == "stage" || action == "import") && (status()["consented"] != true || a["digest"] != digest) {
			return nil, errors.New("confirm this PDF in jobOS before importing")
		}
		var ws resumeWorkspace
		if err = s.resumeTool(ctx, p, "workspace", gin.H{}, &ws); err != nil {
			return nil, err
		}
		if action == "stage" {
			if len(ws.Templates) == 0 || len(ws.Folders) == 0 {
				return nil, errors.New("create a folder and template in Resume-AI first")
			}
			var stage struct {
				Children json.RawMessage
				Warnings json.RawMessage
			}
			if err = s.resumeTool(ctx, p, "import_stage", gin.H{"format": "pdf", "rows": a["rows"]}, &stage); err != nil {
				return nil, err
			}
			if len(stage.Children) == 0 {
				return nil, errors.New("empty import")
			}
			return gin.H{"draft": gin.H{"name": "Imported résumé", "folderId": ws.Folders[0].ID, "design": ws.Templates[0].Design, "children": stage.Children}, "warnings": stage.Warnings}, nil
		}
		if action == "list" {
			drafts := []draftHead{}
			for _, d := range ws.Drafts {
				drafts = append(drafts, d.draftHead)
			}
			out := gin.H{"drafts": drafts, "folders": ws.Folders}
			if len(ws.Templates) > 0 {
				out["design"] = ws.Templates[0].Design
			}
			return out, nil
		}
		var chosen draftHead
		if action == "select" {
			rev, _ := asInt(a["revision"])
			for _, d := range ws.Drafts {
				if d.ID == a["id"] && d.Revision == rev {
					chosen = d.draftHead
				}
			}
		} else {
			draft, ok := a["draft"].(map[string]any)
			if !ok || draft["id"] != nil || draft["revision"] != nil {
				return nil, errors.New("new private draft required")
			}
			// Consume consent before a remote write, including an ambiguous timeout.
			prefs.Consent = ""
			if err = s.saveResumePrefs(ctx, p, prefs, "import_started", ""); err != nil {
				return nil, err
			}
			var saved resumeWorkspace
			if err = s.resumeTool(ctx, p, "draft_save", draft, &saved); err != nil {
				return nil, err
			}
			chosen, err = newResumeDraft(ws, saved)
			if err != nil {
				return nil, err
			}
		}
		if action == "import" {
			out := status()
			out["imported"] = gin.H{"id": chosen.ID, "name": chosen.Name, "revision": chosen.Revision, "url": fmt.Sprintf("%s/resumes/%s/revisions/%d", resumeOrigin(), url.PathEscape(chosen.ID), chosen.Revision)}
			return out, s.saveResumePrefs(ctx, p, prefs, action, "")
		}
		if chosen.ID == "" {
			return nil, errors.New("draft revision unavailable")
		}
		prefs.Base = &resumeBase{draftHead: chosen, Mode: "manual"}
		prefs.Dismissed = false
		prefs.Consent = ""
		prefs.Variants = map[string]*jobResume{}
	case "mode":
		mode := strAny(a["mode"])
		if prefs.Base == nil || (mode != "pdf" && mode != "manual" && mode != "auto") {
			return nil, errors.New("invalid source or mode")
		}
		_, hasID := a["id"]
		_, hasRevision := a["revision"]
		if hasID || hasRevision {
			revision, ok := asInt(a["revision"])
			if !ok || a["id"] != prefs.Base.ID || revision != prefs.Base.Revision {
				return nil, errors.New("resume source changed, refresh before changing tailoring preferences")
			}
		}
		prefs.Base.Mode = mode
		prefs.Dismissed = mode == "pdf"
		prefs.Consent = ""
	default:
		return nil, errors.New("unknown source action")
	}
	return status(), s.saveResumePrefs(ctx, p, prefs, action, "")
}
func newResumeDraft(before, after resumeWorkspace) (draftHead, error) {
	known := map[string]bool{}
	for _, d := range before.Drafts {
		known[d.ID] = true
	}
	var head draftHead
	for _, d := range after.Drafts {
		if !known[d.ID] {
			if head.ID != "" {
				return draftHead{}, errors.New("multiple drafts created, select one explicitly")
			}
			head = d.draftHead
		}
	}
	if head.ID == "" || head.Revision < 1 {
		return head, errors.New("check Resume-AI for the new draft before retrying")
	}
	return head, nil
}
