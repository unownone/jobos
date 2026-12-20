package httpapi

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/store"
)

const (
	resumeIntegration = "/api/integrations/resume-ai"
	resumeCallback    = resumeIntegration + "/callback"
	resumeLinkTTL     = 10 * time.Minute
)

var (
	errResumeProvider    = errors.New("resume_provider_unavailable")
	errResumeCapability  = errors.New("resume_capability_unavailable")
	errResumeReconnect   = errors.New("reconnect_required")
	errResumeDisabled    = errors.New("resume_ai_disabled")
	errResumeForbidden   = errors.New("resume_owner_required")
	errResumeTransaction = errors.New("resume_link_invalid_or_expired")
	errResumeWrongOwner  = errors.New("resume_account_mismatch")
	errResumeStore       = errors.New("resume_link_storage_error")
	errResumeInput       = errors.New("resume_link_invalid_request")
)

type resumeLinkView struct {
	Enabled     bool     `json:"enabled"`
	Linked      bool     `json:"linked"`
	Status      string   `json:"status"`
	Subject     string   `json:"subject,omitempty"`
	RemoteLabel string   `json:"remote_label,omitempty"`
	OwnerLabel  string   `json:"owner_label,omitempty"`
	LinkID      string   `json:"link_id,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	Challenge   string   `json:"challenge,omitempty"`
	Action      string   `json:"action,omitempty"`
}

type resumeLinkRecord struct {
	ID       string
	Issuer   string
	ClientID string
	Owner    resumeRemoteIdentity
	Scopes   []string
	Tokens   resumeTokens
	Expires  time.Time
}

type resumeLinkTxn struct {
	Redirect  string
	Session   string
	Action    string
	ReturnTo  string
	State     string
	Verifier  string
	Expires   time.Time
	Meta      resumeOAuthMetadata
	ClientID  string
	Scopes    []string
	Challenge string
	Pending   resumeLinkRecord
	timer     *time.Timer
}

type resumeTxnKey struct {
	Server  *Server
	Account string
	Owner   string
}

// A deployment with multiple Hub replicas needs a shared lock and transaction
// store before enabling this integration. Transactions fail closed after restart.
var resumeTransactions sync.Map
var resumeOwnerLocks [64]sync.Mutex
var resumeRegisterMu sync.Mutex

func resumeOwnerLock(p principal) *sync.Mutex {
	sum := sha256.Sum256([]byte(p.AccountID + "\x00" + p.UserID))
	return &resumeOwnerLocks[sum[0]%byte(len(resumeOwnerLocks))]
}

func resumeOwner(p principal) bool {
	return p.Role == "admin" && p.AccountID != "" && p.UserID != ""
}

func resumeBrowserOwner(p principal) bool {
	return resumeOwner(p) && p.Auth == "session" && p.SessionID != ""
}

func parseResumeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (s *Server) resumeLinkProviderConfig() (resumeProvider, error) {
	if !strings.EqualFold(os.Getenv("RESUME_AI_ENABLED"), "true") {
		return resumeProvider{}, errResumeDisabled
	}
	origin := strings.TrimSpace(os.Getenv("RESUME_AI_ORIGIN"))
	if origin == "" {
		origin = "https://resumes.ikr.one"
	}
	origin, hub := parseResumeOrigin(origin), parseResumeOrigin(s.Cfg.PublicURL)
	raw := strings.TrimSpace(os.Getenv("RESUME_AI_SECRET_KEY"))
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		key, err = base64.RawURLEncoding.DecodeString(raw)
	}
	if origin == "" || hub == "" || err != nil || len(key) != 32 || origin == hub {
		return resumeProvider{}, errResumeStore
	}
	return resumeProvider{Origin: origin, Redirect: hub + resumeCallback, Key: key, ClientID: strings.TrimSpace(os.Getenv("RESUME_AI_CLIENT_ID"))}, nil
}

func resumeLinkBlob(p principal) string {
	return "resume-ai/links/" + hash(p.UserID)
}

func (s *Server) saveResumeLink(ctx context.Context, p principal, cfg resumeProvider, record resumeLinkRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return errResumeStore
	}
	aead, err := resumeLinkCipher(cfg.Key)
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return errResumeStore
	}
	key := resumeLinkBlob(p)
	sealed := aead.Seal(nonce, nonce, data, []byte(p.AccountID+"\x00"+key))
	if s.Blobs.Put(ctx, p.AccountID, key, sealed, "application/octet-stream", "") != nil {
		return errResumeStore
	}
	return nil
}

func (s *Server) loadResumeLink(ctx context.Context, p principal, cfg resumeProvider) (resumeLinkRecord, error) {
	var record resumeLinkRecord
	key := resumeLinkBlob(p)
	object, err := s.Blobs.Get(ctx, p.AccountID, key)
	if errors.Is(err, blob.ErrNotFound) {
		return record, nil
	}
	if err != nil {
		return record, errResumeStore
	}
	aead, err := resumeLinkCipher(cfg.Key)
	if err != nil || len(object.Content) < aead.NonceSize() {
		return record, errResumeStore
	}
	nonce := object.Content[:aead.NonceSize()]
	data, err := aead.Open(nil, nonce, object.Content[aead.NonceSize():], []byte(p.AccountID+"\x00"+key))
	if err != nil || json.Unmarshal(data, &record) != nil || record.ID == "" || record.Owner.Subject == "" {
		return resumeLinkRecord{}, errResumeStore
	}
	return record, nil
}

func resumeLinkCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errResumeStore
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errResumeStore
	}
	return aead, nil
}

func (s *Server) resumeLinkClient(ctx context.Context, cfg resumeProvider, meta resumeOAuthMetadata) (string, error) {
	if cfg.ClientID != "" {
		return cfg.ClientID, nil
	}
	resumeRegisterMu.Lock()
	defer resumeRegisterMu.Unlock()
	// Public client identifiers are environment-wide and carry no credentials.
	const storageAccount = "_resume-ai"
	key := "oauth-client/" + hash(cfg.Origin+"\x00"+cfg.Redirect)
	object, err := s.Blobs.Get(ctx, storageAccount, key)
	if err == nil && len(object.Content) != 0 {
		return string(object.Content), nil
	}
	if !errors.Is(err, blob.ErrNotFound) {
		return "", errResumeStore
	}
	if meta.Register == "" {
		return "", errResumeCapability
	}
	grants := []string{"authorization_code"}
	if resumeIncludes(meta.GrantTypes, "refresh_token") {
		grants = append(grants, "refresh_token")
	}
	data, _ := json.Marshal(map[string]any{
		"client_name":                "jobOS",
		"redirect_uris":              []string{cfg.Redirect},
		"token_endpoint_auth_method": "none",
		"grant_types":                grants,
		"response_types":             []string{"code"},
	})
	var registered struct {
		ID        string   `json:"client_id"`
		Redirects []string `json:"redirect_uris"`
	}
	_, err = resumeProviderRequest(ctx, http.MethodPost, meta.Register, "application/json", "", bytes.NewReader(data), "", "", &registered)
	if err != nil || registered.ID == "" || !resumeIncludes(registered.Redirects, cfg.Redirect) {
		return "", errResumeProvider
	}
	if s.Blobs.Put(ctx, storageAccount, key, []byte(registered.ID), "text/plain", "") != nil {
		return "", errResumeStore
	}
	return registered.ID, nil
}

func resumeNewSecret() string {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		panic("unable to generate OAuth secret")
	}
	return base64.RawURLEncoding.EncodeToString(value)
}

func (s *Server) resumeTxnKey(p principal) resumeTxnKey {
	return resumeTxnKey{s, p.AccountID, p.UserID}
}

func (s *Server) currentResumeTxn(p principal) *resumeLinkTxn {
	value, ok := resumeTransactions.Load(s.resumeTxnKey(p))
	if !ok {
		return nil
	}
	return value.(*resumeLinkTxn)
}

func (s *Server) dropResumeTxn(ctx context.Context, p principal, cfg resumeProvider) {
	if txn := s.currentResumeTxn(p); txn != nil {
		resumeTransactions.Delete(s.resumeTxnKey(p))
		txn.timer.Stop()
		_ = cfg.revoke(ctx, txn.Meta, txn.ClientID, txn.Pending.Tokens)
	}
}

func (s *Server) startResumeLink(ctx context.Context, p principal, action, returnTo string) (string, error) {
	if !resumeBrowserOwner(p) {
		return "", errResumeForbidden
	}
	if returnTo == "" {
		returnTo = "/profile"
	}
	if returnTo != "/profile" && returnTo != "/onboarding" {
		return "", errResumeInput
	}
	scopes := []string{"read"}
	switch action {
	case "", "select":
		action = "select"
	case "import", "tailor":
		scopes = append(scopes, "write")
	default:
		return "", errResumeInput
	}
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		return "", err
	}
	mu := resumeOwnerLock(p)
	mu.Lock()
	defer mu.Unlock()
	meta, err := cfg.discover(ctx)
	if err != nil {
		return "", err
	}
	for _, scope := range scopes {
		if !resumeIncludes(meta.Scopes, scope) {
			return "", errResumeCapability
		}
	}
	client, err := s.resumeLinkClient(ctx, cfg, meta)
	if err != nil {
		return "", err
	}
	s.dropResumeTxn(ctx, p, cfg)
	txn := &resumeLinkTxn{
		Redirect: cfg.Redirect, Session: p.SessionID, Action: action, ReturnTo: returnTo,
		State: resumeNewSecret(), Verifier: resumeNewSecret(),
		Expires: time.Now().Add(resumeLinkTTL), Meta: meta, ClientID: client, Scopes: scopes,
	}
	txn.timer = time.AfterFunc(resumeLinkTTL, func() {
		mu.Lock()
		defer mu.Unlock()
		if s.currentResumeTxn(p) == txn {
			s.dropResumeTxn(context.Background(), p, cfg)
		}
	})
	resumeTransactions.Store(s.resumeTxnKey(p), txn)
	sum := sha256.Sum256([]byte(txn.Verifier))
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {client},
		"redirect_uri":          {cfg.Redirect},
		"scope":                 {strings.Join(scopes, " ")},
		"state":                 {txn.State},
		"resource":              {cfg.resource()},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	return meta.Authorization + "?" + query.Encode(), nil
}

func (s *Server) resumeLinkCallbackResult(ctx context.Context, p principal, host string, query url.Values) (string, error) {
	if !resumeBrowserOwner(p) {
		return "", errResumeForbidden
	}
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		return "", err
	}
	redirect, _ := url.Parse(cfg.Redirect)
	if !strings.EqualFold(host, redirect.Host) {
		return "", errResumeTransaction
	}
	for _, param := range []string{"state", "iss", "code", "error"} {
		if len(query[param]) > 1 {
			return "", errResumeTransaction
		}
	}
	mu := resumeOwnerLock(p)
	mu.Lock()
	defer mu.Unlock()
	txn := s.currentResumeTxn(p)
	if txn == nil || txn.Session != p.SessionID || txn.State == "" || !constEq(txn.State, query.Get("state")) ||
		txn.Redirect != cfg.Redirect || txn.Meta.Issuer != cfg.Origin || query.Get("iss") != txn.Meta.Issuer || time.Now().After(txn.Expires) {
		return "", errResumeTransaction
	}
	txn.State = ""
	verifier := txn.Verifier
	txn.Verifier = ""
	cancel := txn.ReturnTo + "?resume_ai=cancelled"
	if query.Get("error") != "" && query.Get("code") == "" {
		s.dropResumeTxn(ctx, p, cfg)
		return cancel, nil
	}
	if query.Get("code") == "" || query.Get("error") != "" || len(query.Get("code")) > 2048 {
		s.dropResumeTxn(ctx, p, cfg)
		return "", errResumeTransaction
	}
	existing, err := s.loadResumeLink(ctx, p, cfg)
	if err != nil {
		s.dropResumeTxn(ctx, p, cfg)
		return "", err
	}
	tokens, err := cfg.exchange(ctx, txn.Meta, txn.ClientID, url.Values{
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {cfg.Redirect},
		"code":          {query.Get("code")},
		"code_verifier": {verifier},
	}, txn.Scopes)
	txn.Pending.Tokens = tokens
	if err != nil {
		s.dropResumeTxn(ctx, p, cfg)
		return "", err
	}
	mcp, err := openResumeMCP(ctx, cfg.resource(), tokens.Access)
	if err != nil {
		s.dropResumeTxn(ctx, p, cfg)
		return "", err
	}
	identity, err := mcp.identity(ctx)
	if err != nil {
		s.dropResumeTxn(ctx, p, cfg)
		return "", err
	}
	if existing.ID != "" && (existing.Issuer != cfg.Origin || existing.Owner.Subject != identity.Subject) {
		s.dropResumeTxn(ctx, p, cfg)
		return "", errResumeWrongOwner
	}
	id := existing.ID
	if id == "" {
		id = newID("rl_")
	}
	txn.Pending = resumeLinkRecord{
		ID: id, Issuer: cfg.Origin, ClientID: txn.ClientID, Owner: identity, Scopes: txn.Scopes,
		Tokens: tokens, Expires: time.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second),
	}
	txn.Challenge = resumeNewSecret()
	return txn.ReturnTo + "?resume_ai=confirm", nil
}

func (s *Server) confirmResumeLink(ctx context.Context, p principal, challenge, decision string) error {
	if !resumeBrowserOwner(p) {
		return errResumeForbidden
	}
	if decision != "allow" && decision != "deny" {
		return errResumeInput
	}
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		return err
	}
	mu := resumeOwnerLock(p)
	mu.Lock()
	defer mu.Unlock()
	txn := s.currentResumeTxn(p)
	if txn == nil || txn.Session != p.SessionID || txn.Challenge == "" || !constEq(txn.Challenge, challenge) ||
		txn.Redirect != cfg.Redirect || txn.Pending.Issuer != cfg.Origin || time.Now().After(txn.Expires) || time.Now().After(txn.Pending.Expires) {
		return errResumeTransaction
	}
	if decision == "deny" {
		s.dropResumeTxn(ctx, p, cfg)
		s.resumeLinkEvent(ctx, p, "resume_link_cancelled")
		return nil
	}
	old, err := s.loadResumeLink(ctx, p, cfg)
	if err != nil {
		return err
	}
	if old.ID != "" && (old.Owner.Subject != txn.Pending.Owner.Subject || old.Issuer != txn.Pending.Issuer) {
		return errResumeWrongOwner
	}
	if old.ID == "" {
		if err := s.clearResumeSource(ctx, p); err != nil {
			return errResumeStore
		}
	}
	if err := s.saveResumeLink(ctx, p, cfg, txn.Pending); err != nil {
		return err
	}
	previous := old.Tokens
	txn.Pending.Tokens = resumeTokens{}
	s.dropResumeTxn(ctx, p, cfg)
	_ = cfg.revoke(ctx, txn.Meta, old.ClientID, previous)
	s.resumeLinkEvent(ctx, p, "resume_link_confirmed")
	return nil
}

func (s *Server) resumeLinkStatus(ctx context.Context, p principal) (resumeLinkView, error) {
	view := resumeLinkView{Status: "disabled"}
	if !resumeOwner(p) {
		return view, errResumeForbidden
	}
	cfg, err := s.resumeLinkProviderConfig()
	if errors.Is(err, errResumeDisabled) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	view.Enabled, view.Status = true, "disconnected"
	if resumeBrowserOwner(p) {
		view.OwnerLabel = p.Actor
	}
	mu := resumeOwnerLock(p)
	mu.Lock()
	defer mu.Unlock()
	record, err := s.loadResumeLink(ctx, p, cfg)
	if err != nil {
		return view, err
	}
	if record.ID != "" {
		view.Linked, view.Status = true, "connected"
		view.LinkID, view.Subject, view.RemoteLabel, view.Scopes = record.ID, record.Owner.Subject, record.Owner.Label, record.Scopes
		if record.Issuer != cfg.Origin || (time.Now().After(record.Expires) && record.Tokens.Refresh == "") {
			view.Status = "reconnect_required"
		}
	}
	txn := s.currentResumeTxn(p)
	if txn != nil && resumeBrowserOwner(p) && txn.Session == p.SessionID && txn.Challenge != "" &&
		txn.Pending.Issuer == cfg.Origin && time.Now().Before(txn.Expires) && time.Now().Before(txn.Pending.Expires) {
		view.Status, view.Challenge, view.RemoteLabel, view.OwnerLabel, view.Action = "pending_confirmation", txn.Challenge, txn.Pending.Owner.Label, p.Actor, txn.Action
	}
	return view, nil
}

func (s *Server) resumeLinkDisconnect(ctx context.Context, p principal) error {
	if !resumeOwner(p) {
		return errResumeForbidden
	}
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		return err
	}
	mu := resumeOwnerLock(p)
	mu.Lock()
	defer mu.Unlock()
	record, err := s.loadResumeLink(ctx, p, cfg)
	if err != nil {
		return err
	}
	if s.Blobs.Delete(ctx, p.AccountID, resumeLinkBlob(p)) != nil {
		return errResumeStore
	}
	s.dropResumeTxn(ctx, p, cfg)
	sourceErr := s.clearResumeSource(ctx, p)
	s.resumeLinkEvent(ctx, p, "resume_link_disconnected")
	if record.ID != "" && record.Issuer == cfg.Origin {
		if meta, err := cfg.discover(ctx); err == nil {
			_ = cfg.revoke(ctx, meta, record.ClientID, record.Tokens)
		}
	}
	return sourceErr
}

func (s *Server) resumeLinkEvent(ctx context.Context, p principal, action string) {
	_, _ = s.DB.AddEvent(ctx, store.Event{AccountID: p.AccountID, TS: now(), ActorRole: "admin", Action: action})
}

func (s *Server) resumeTool(ctx context.Context, p principal, name string, args gin.H, out any) error {
	if !resumeOwner(p) {
		return errResumeForbidden
	}
	write := false
	switch name {
	case "workspace", "draft_compare", "resume_preview", "block_get", "draft_verify", "import_stage", "history":
	case "draft_save":
		if args["id"] != nil || args["revision"] != nil {
			return errResumeInput
		}
		write = true
	case "draft_fork", "block_propose":
		write = true
	default:
		return errResumeCapability
	}
	cfg, err := s.resumeLinkProviderConfig()
	if err != nil {
		return err
	}
	mu := resumeOwnerLock(p)
	mu.Lock()
	defer mu.Unlock()
	record, err := s.loadResumeLink(ctx, p, cfg)
	if err != nil {
		return err
	}
	if record.ID == "" || record.Issuer != cfg.Origin {
		return errResumeReconnect
	}
	if write && !resumeIncludes(record.Scopes, "write") {
		return errResumeCapability
	}
	if time.Until(record.Expires) <= 10*time.Second && record.Tokens.Refresh != "" {
		record, err = s.refreshResumeLink(ctx, p, cfg, record)
		if err != nil {
			return err
		}
	}
	if time.Now().After(record.Expires) {
		return errResumeReconnect
	}
	mcp, err := openResumeMCP(ctx, cfg.resource(), record.Tokens.Access)
	if err == nil {
		err = mcp.call(ctx, name, args, out)
	}
	if errors.Is(err, errResumeReconnect) {
		record.Expires = time.Now()
		record.Tokens = resumeTokens{}
		_ = s.saveResumeLink(ctx, p, cfg, record)
	}
	return err
}

func (s *Server) refreshResumeLink(ctx context.Context, p principal, cfg resumeProvider, record resumeLinkRecord) (resumeLinkRecord, error) {
	meta, err := cfg.discover(ctx)
	if err != nil {
		return record, err
	}
	// Persist a tombstone before a possibly rotating exchange. A crash or
	// ambiguous result must never lead to reuse of a consumed refresh token.
	previous := record.Tokens.Refresh
	record.Tokens.Refresh = ""
	record.Expires = time.Now()
	if err := s.saveResumeLink(ctx, p, cfg, record); err != nil {
		return record, err
	}
	tokens, err := cfg.exchange(ctx, meta, record.ClientID, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {previous},
	}, record.Scopes)
	if err != nil {
		_ = cfg.revoke(ctx, meta, record.ClientID, tokens)
		return record, errResumeReconnect
	}
	mcp, err := openResumeMCP(ctx, cfg.resource(), tokens.Access)
	var identity resumeRemoteIdentity
	if err == nil {
		identity, err = mcp.identity(ctx)
	}
	if err != nil || identity.Subject != record.Owner.Subject {
		_ = cfg.revoke(ctx, meta, record.ClientID, tokens)
		return record, errResumeReconnect
	}
	record.Tokens, record.Owner = tokens, identity
	record.Expires = time.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second)
	if err := s.saveResumeLink(ctx, p, cfg, record); err != nil {
		_ = cfg.revoke(ctx, meta, record.ClientID, tokens)
		return record, err
	}
	return record, nil
}

func (s *Server) resumeLinkStartURL() string {
	origin := parseResumeOrigin(s.Cfg.PublicURL)
	if origin == "" {
		return resumeIntegration + "/start"
	}
	return origin + resumeIntegration + "/start"
}

func (s *Server) mountResumeLink(r *gin.Engine) {
	r.GET(resumeIntegration+"/start", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusSeeOther, "/profile?resume_ai=start")
	})
	group := r.Group(resumeIntegration, s.requireAuth)
	group.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
	})
	group.GET("/status", s.resumeLinkStatusHTTP)
	group.POST("/start", func(c *gin.Context) {
		var input struct {
			Action   string `json:"action"`
			ReturnTo string `json:"return_to"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			resumeLinkFail(c, errResumeInput)
			return
		}
		target, err := s.startResumeLink(c.Request.Context(), principalFrom(c), input.Action, input.ReturnTo)
		if err != nil {
			resumeLinkFail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"authorization_url": target})
	})
	group.GET("/callback", func(c *gin.Context) {
		values, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil {
			resumeLinkFail(c, errResumeTransaction)
			return
		}
		target, err := s.resumeLinkCallbackResult(c.Request.Context(), principalFrom(c), c.Request.Host, values)
		if err != nil {
			resumeLinkFail(c, err)
			return
		}
		c.Redirect(http.StatusSeeOther, target)
	})
	group.POST("/confirm", func(c *gin.Context) {
		var input struct {
			Challenge string `json:"challenge"`
			Decision  string `json:"decision"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			resumeLinkFail(c, errResumeInput)
			return
		}
		p := principalFrom(c)
		stripe := &resumeStripes[sha256.Sum256([]byte(p.AccountID))[0]%64]
		stripe.Lock()
		defer stripe.Unlock()
		if err := s.confirmResumeLink(c.Request.Context(), p, input.Challenge, input.Decision); err != nil {
			resumeLinkFail(c, err)
			return
		}
		s.resumeLinkStatusHTTP(c)
	})
	group.POST("/disconnect", func(c *gin.Context) {
		p := principalFrom(c)
		if !resumeBrowserOwner(p) {
			resumeLinkFail(c, errResumeForbidden)
			return
		}
		stripe := &resumeStripes[sha256.Sum256([]byte(p.AccountID))[0]%64]
		stripe.Lock()
		defer stripe.Unlock()
		if err := s.resumeLinkDisconnect(c.Request.Context(), p); err != nil {
			resumeLinkFail(c, err)
			return
		}
		s.resumeLinkStatusHTTP(c)
	})
}

func (s *Server) resumeLinkStatusHTTP(c *gin.Context) {
	status, err := s.resumeLinkStatus(c.Request.Context(), principalFrom(c))
	if err != nil {
		resumeLinkFail(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func resumeLinkFail(c *gin.Context, err error) {
	status, code := http.StatusInternalServerError, errResumeStore.Error()
	switch {
	case errors.Is(err, errResumeForbidden):
		status, code = http.StatusForbidden, err.Error()
	case errors.Is(err, errResumeDisabled):
		status, code = http.StatusNotFound, err.Error()
	case errors.Is(err, errResumeInput), errors.Is(err, errResumeTransaction):
		status, code = http.StatusBadRequest, err.Error()
	case errors.Is(err, errResumeWrongOwner), errors.Is(err, errResumeCapability), errors.Is(err, errResumeReconnect):
		status, code = http.StatusConflict, err.Error()
	case errors.Is(err, errResumeProvider):
		status, code = http.StatusBadGateway, err.Error()
	}
	c.JSON(status, gin.H{"detail": code, "code": code})
}
