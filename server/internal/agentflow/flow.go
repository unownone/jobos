package agentflow

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	accessPrefix  = "jhmcp_at_"
	refreshPrefix = "jhmcp_rt_"
	clientPrefix  = "jhmcp_cid_"
	codePrefix    = "jhmcp_cd_"
	scope         = "jobos"
	ExpiresInSec  = 600
)

var ErrInvalidGrant = errors.New("invalid_grant")
var ErrOAuthNotFound = errors.New("oauth record not found")
var ErrOAuthStorage = errors.New("oauth storage failure")

type Client struct {
	ID         string
	Name       string
	Redirects  []string
	AuthMethod string
	SecretHash string
	CreatedAt  string
}

type Code struct {
	Hash      string
	ClientID  string
	AccountID string
	UserID    string
	Redirect  string
	Challenge string
	Scope     string
	ExpiresAt string
	UsedAt    string
}

type Grant struct {
	ID                  string
	AccountID           string
	UserID              string
	ClientID            string
	ClientName          string
	Scope               string
	AccessHash          string
	RefreshHash         string
	PreviousRefreshHash string
	AccessExpiresAt     string
	RefreshExpiresAt    string
	SessionID           string
	RevokedAt           string
	LastUsedAt          string
}

type AgentSession struct {
	ID           string
	AccountID    string
	GrantID      string
	Label        string
	Track        string
	Lanes        []string
	Capabilities Capabilities
	Status       string
	AgentName    string
	// RunBrief holds "just this run" answers for a lane that has not started.
	// They are not the profile and not memory. Ending the session drops them
	// when no loop was started. Once a loop starts they move onto that loop.
	RunBrief map[string]map[string]string `json:"run_brief,omitempty"`
}

type Steer struct {
	ID        string `json:"id"`
	Body      string `json:"body"`
	SessionID string `json:"session_id,omitempty"`
	CreatedAt string `json:"created_at"`
}

type Use struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	SessionID string `json:"session_id"`
	CreatedAt string `json:"created_at"`
}

type Loop struct {
	ID             string   `json:"id"`
	Lane           string   `json:"lane"`
	SessionID      string   `json:"session_id"`
	Status         string   `json:"status"`
	LastTickAt     string   `json:"last_tick_at,omitempty"`
	LastMemoryAt   string   `json:"last_memory_at,omitempty"`
	MemoryIDs      []string `json:"memory_ids,omitempty"`
	JobIDs         []string `json:"job_ids,omitempty"`
	AskUser        any      `json:"ask_user,omitempty"`
	SkillifyAnswer string   `json:"skillify_answer,omitempty"`
	// EndOutcome is the status before awaiting_skillify (blocked, done, or running).
	// The end nudge is computed from this after skillify answers, so a blocked loop
	// does not look finished.
	EndOutcome string `json:"end_outcome,omitempty"`
	Note       string `json:"note,omitempty"`
	// AccountID scopes the loop to one account. One loop runs per lane per account.
	AccountID string `json:"account_id,omitempty"`
	// CreatedAt orders two running loops in the same lane. The newer one stays.
	CreatedAt string `json:"created_at,omitempty"`
	// AdvanceGen increments once per applied advance. A call that waited sees a
	// newer generation and does not apply its stale payload.
	AdvanceGen int `json:"advance_gen,omitempty"`
	// RunValues are "just this run" answers that moved onto the loop at start.
	// They expire at end_loop. Ending the session that captured them does not.
	RunValues map[string]string `json:"run_values,omitempty"`
}

type Flow struct {
	mu        sync.Mutex
	lanesMu   sync.Mutex
	laneLocks map[string]*sync.Mutex
	backend   Backend
	clients   map[string]Client
	codes     map[string]Code
	approvals map[string]bool
	grants    map[string]Grant
	sessions  map[string]AgentSession
	agents    map[string]AgentIdentity
	steers    []Steer
	uses      []Use
	loops     []Loop
	spent     map[string]map[string]bool
}

// SharedOAuthBackend exposes the OAuth operations that must be consistent
// across server instances. Other agent-flow state remains process-local.
type SharedOAuthBackend interface {
	FindOAuthClient(id string) (Client, error)
	ConsumeOAuthCode(hash, at string) (Code, error)
	FindOAuthGrantByAccessHash(hash, at string) (Grant, error)
	RotateOAuthGrant(clientID, presentedRefreshHash string, replacement Grant, at string) (Grant, bool, error)
}

func New() *Flow {
	return &Flow{
		clients: map[string]Client{}, codes: map[string]Code{}, approvals: map[string]bool{}, grants: map[string]Grant{},
		sessions: map[string]AgentSession{}, agents: map[string]AgentIdentity{}, spent: map[string]map[string]bool{},
	}
}

func (f *Flow) RegisterClient(name, method string, redirects []string) (map[string]any, error) {
	method = strings.TrimSpace(method)
	if method == "" {
		method = "none"
	}
	if method != "none" && method != "client_secret_post" {
		return nil, errors.New("token_endpoint_auth_method must be none or client_secret_post")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "AI client"
	}
	if ImpersonatesClient(name) {
		return nil, errors.New("client_name must not impersonate a known app")
	}
	if len(name) > 120 {
		name = name[:120]
	}
	var uris []string
	for _, uri := range redirects {
		text := strings.TrimSpace(uri)
		if !RedirectURIAllowed(text) {
			return nil, errors.New("redirect_uri is not allowed: " + text)
		}
		if !contains(uris, text) {
			uris = append(uris, text)
		}
	}
	if len(uris) == 0 {
		return nil, errors.New("redirect_uris is required")
	}
	id := clientPrefix + token(24)
	secret := ""
	hash := ""
	if method == "client_secret_post" {
		secret = "jhmcp_cs_" + token(32)
		hash = sha(secret)
	}
	client := Client{ID: id, Name: name, Redirects: uris, AuthMethod: method, SecretHash: hash, CreatedAt: now()}
	f.mu.Lock()
	f.clients[id] = client
	err := f.persistClient(client)
	f.mu.Unlock()
	if err != nil {
		f.mu.Lock()
		delete(f.clients, id)
		f.mu.Unlock()
		return nil, fmt.Errorf("%w: %v", ErrOAuthStorage, err)
	}
	out := map[string]any{
		"client_id": id, "client_name": name, "redirect_uris": uris,
		"token_endpoint_auth_method": method,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"scope":                      scope,
	}
	if secret != "" {
		out["client_secret"] = secret
	}
	return out, nil
}

func (f *Flow) Client(id string) (Client, bool, error) {
	f.mu.Lock()
	b := f.backend
	cached, cachedOK := f.clients[id]
	f.mu.Unlock()
	if shared, ok := b.(SharedOAuthBackend); ok {
		client, err := shared.FindOAuthClient(id)
		if err != nil {
			if errors.Is(err, ErrOAuthNotFound) {
				return Client{}, false, nil
			}
			return Client{}, false, err
		}
		return client, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return cached, cachedOK, nil
}

func (f *Flow) SecretOK(client Client, secret string) bool {
	if client.AuthMethod == "none" {
		return true
	}
	if secret == "" || client.SecretHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(sha(secret)), []byte(client.SecretHash)) == 1
}

func (f *Flow) IssueCode(clientID, accountID, userID, redirectURI, challenge string) (string, error) {
	code := codePrefix + token(32)
	row := Code{
		Hash: sha(code), ClientID: clientID, AccountID: accountID, UserID: userID,
		Redirect: redirectURI, Challenge: challenge, Scope: scope,
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	}
	f.mu.Lock()
	f.codes[row.Hash] = row
	err := f.persistCode(row)
	if err != nil {
		delete(f.codes, row.Hash)
	}
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	return code, nil
}

func (f *Flow) ExchangeCode(code, clientID, redirectURI, verifier string) (map[string]any, error) {
	if shared, ok := f.backend.(SharedOAuthBackend); ok {
		client, err := shared.FindOAuthClient(clientID)
		if err != nil {
			if errors.Is(err, ErrOAuthNotFound) {
				return nil, ErrInvalidGrant
			}
			return nil, err
		}
		row, err := shared.ConsumeOAuthCode(sha(code), now())
		if err != nil {
			if errors.Is(err, ErrOAuthNotFound) {
				return nil, ErrInvalidGrant
			}
			return nil, err
		}
		if row.ClientID != clientID || row.Redirect != redirectURI || !PKCEVerifierOK(verifier) || PKCSES256(verifier) != row.Challenge {
			return nil, ErrInvalidGrant
		}
		f.mu.Lock()
		out, err := f.mintLocked(row.AccountID, row.UserID, clientID, client.Name, row.Scope, "", "")
		f.mu.Unlock()
		return out, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.codes[sha(code)]
	if !ok || row.UsedAt != "" || row.ExpiresAt < now() {
		return nil, ErrInvalidGrant
	}
	if row.ClientID != clientID || row.Redirect != redirectURI || !PKCEVerifierOK(verifier) || PKCSES256(verifier) != row.Challenge {
		row.UsedAt = now()
		f.codes[row.Hash] = row
		f.persistCode(row)
		return nil, ErrInvalidGrant
	}
	row.UsedAt = now()
	f.codes[row.Hash] = row
	f.persistCode(row)
	client := f.clients[clientID]
	name := client.Name
	if name == "" {
		name = "AI client"
	}
	return f.mintLocked(row.AccountID, row.UserID, clientID, name, row.Scope, "", "")
}

func (f *Flow) Refresh(refreshToken, clientID string) (map[string]any, error) {
	if shared, ok := f.backend.(SharedOAuthBackend); ok {
		digest := sha(refreshToken)
		access := accessPrefix + token(32)
		refresh := refreshPrefix + token(32)
		replacement := Grant{AccessHash: sha(access), RefreshHash: sha(refresh), AccessExpiresAt: time.Now().UTC().Add(AccessTTL).Format(time.RFC3339), RefreshExpiresAt: time.Now().UTC().Add(RefreshTTL).Format(time.RFC3339), LastUsedAt: now()}
		grant, replay, err := shared.RotateOAuthGrant(clientID, digest, replacement, now())
		if err != nil {
			if errors.Is(err, ErrOAuthNotFound) {
				return nil, ErrInvalidGrant
			}
			return nil, err
		}
		if replay {
			return nil, ErrInvalidGrant
		}
		f.mu.Lock()
		f.grants[grant.ID] = grant
		f.mu.Unlock()
		return map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": ExpiresInSec, "refresh_token": refresh, "scope": grant.Scope, "grant_id": grant.ID}, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	digest := sha(refreshToken)
	var grant Grant
	found := false
	for _, row := range f.grants {
		if row.ClientID != clientID || row.RevokedAt != "" {
			continue
		}
		if row.RefreshHash == digest || row.PreviousRefreshHash == digest || f.spent[row.ID][digest] {
			grant = row
			found = true
			break
		}
	}
	if !found || grant.RefreshExpiresAt < now() {
		return nil, ErrInvalidGrant
	}
	if subtle.ConstantTimeCompare([]byte(digest), []byte(grant.RefreshHash)) != 1 {
		grant.RevokedAt = now()
		f.grants[grant.ID] = grant
		f.persistGrant(grant)
		return nil, ErrInvalidGrant
	}
	return f.mintLocked(grant.AccountID, grant.UserID, grant.ClientID, grant.ClientName, grant.Scope, grant.SessionID, grant.ID)
}

func (f *Flow) mintLocked(accountID, userID, clientID, clientName, scopeValue, sessionID, replaceID string) (map[string]any, error) {
	access := accessPrefix + token(32)
	refresh := refreshPrefix + token(32)
	id := replaceID
	if id == "" {
		id = "mgr_" + token(8)
	}
	prev := ""
	if replaceID != "" {
		prev = f.grants[replaceID].RefreshHash
		if f.spent[id] == nil {
			f.spent[id] = map[string]bool{}
		}
		f.spent[id][prev] = true
		f.persistSpent(id, prev)
	}
	grant := Grant{
		ID: id, AccountID: accountID, UserID: userID, ClientID: clientID, ClientName: clientName, Scope: scopeValue,
		AccessHash: sha(access), RefreshHash: sha(refresh), PreviousRefreshHash: prev,
		AccessExpiresAt:  time.Now().UTC().Add(AccessTTL).Format(time.RFC3339),
		RefreshExpiresAt: time.Now().UTC().Add(RefreshTTL).Format(time.RFC3339),
		SessionID:        sessionID, LastUsedAt: now(),
	}
	f.grants[id] = grant
	if err := f.persistGrant(grant); err != nil {
		delete(f.grants, id)
		return nil, err
	}
	return map[string]any{
		"access_token": access, "token_type": "Bearer", "expires_in": ExpiresInSec,
		"refresh_token": refresh, "scope": scopeValue, "grant_id": id,
	}, nil
}

func (f *Flow) GrantForAccess(token string) (Grant, string, error) {
	if token == "" {
		return Grant{}, "invalid_token", nil
	}
	if shared, ok := f.backend.(SharedOAuthBackend); ok {
		grant, err := shared.FindOAuthGrantByAccessHash(sha(token), now())
		if err != nil {
			if errors.Is(err, ErrOAuthNotFound) {
				return Grant{}, "invalid_token", nil
			}
			return Grant{}, "", err
		}
		f.mu.Lock()
		f.grants[grant.ID] = grant
		f.mu.Unlock()
		return grant, "", nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	digest := sha(token)
	for id, grant := range f.grants {
		if grant.AccessHash != digest {
			continue
		}
		if grant.RevokedAt != "" || grant.AccessExpiresAt < now() {
			return Grant{}, "invalid_token", nil
		}
		grant.LastUsedAt = now()
		f.grants[id] = grant
		f.persistGrant(grant)
		return grant, "", nil
	}
	return Grant{}, "invalid_token", nil
}

func (f *Flow) EnsureSession(grant Grant) AgentSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	current := f.grants[grant.ID]
	if current.SessionID != "" {
		if session, ok := f.sessions[current.SessionID]; ok && session.Status == "active" {
			return session
		}
	}
	session := AgentSession{
		ID: "ags_" + token(8), AccountID: current.AccountID, GrantID: current.ID,
		Label: current.ClientName, Status: "active", Capabilities: Capabilities{},
	}
	f.sessions[session.ID] = session
	current.SessionID = session.ID
	f.grants[current.ID] = current
	f.persistGrant(current)
	return session
}

func (f *Flow) EndSession(accountID, sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[sessionID]
	if !ok || session.AccountID != accountID {
		return
	}
	session.Status = "ended"
	// "Just this run" answers that never reached a loop expire with the session.
	// A loop that already copied them keeps those values, and this does not end it.
	session.RunBrief = nil
	f.sessions[sessionID] = session
	for id, grant := range f.grants {
		if grant.SessionID == sessionID {
			grant.SessionID = ""
			f.grants[id] = grant
			f.persistGrant(grant)
		}
	}
}

func (f *Flow) SetLabel(sessionID, label string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session := f.sessions[sessionID]
	if len(label) > 120 {
		label = label[:120]
	}
	session.Label = label
	f.sessions[sessionID] = session
}

func (f *Flow) UpdateSession(session AgentSession) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[session.ID] = session
}

func (f *Flow) Session(id string) (AgentSession, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[id]
	return session, ok
}

func (f *Flow) AddSteer(accountID, userID, body, sessionID string) (Steer, error) {
	body = strings.TrimSpace(body)
	if len(body) < 8 {
		return Steer{}, errors.New("steer is too short")
	}
	steer := Steer{ID: "str_" + token(6), Body: body, SessionID: sessionID, CreatedAt: now()}
	f.mu.Lock()
	f.steers = append(f.steers, steer)
	f.mu.Unlock()
	_ = accountID
	_ = userID
	return steer, nil
}

func (f *Flow) Steers(accountID string) []Steer {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.steers == nil {
		return []Steer{}
	}
	_ = accountID
	out := append([]Steer(nil), f.steers...)
	return out
}

func (f *Flow) RecordUse(sessionID, kind, name string) Use {
	use := Use{ID: "use_" + token(6), Kind: kind, Name: name, SessionID: sessionID, CreatedAt: now()}
	f.mu.Lock()
	f.uses = append(f.uses, use)
	f.mu.Unlock()
	return use
}

func (f *Flow) Uses() []Use {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.uses == nil {
		return []Use{}
	}
	return append([]Use(nil), f.uses...)
}

func (f *Flow) RunningLoop(sessionID, lane string) (Loop, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, loop := range f.loops {
		if loop.SessionID == sessionID && loop.Lane == lane && loop.Status != "ended" && loop.Status != "awaiting_skillify" {
			return loop, true
		}
	}
	return Loop{}, false
}

func (f *Flow) Consented(userID, clientID, scope string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.approvals[consentKey(userID, clientID, scope)]
}

func (f *Flow) RememberConsent(userID, clientID, scope string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.approvals == nil {
		f.approvals = map[string]bool{}
	}
	f.approvals[consentKey(userID, clientID, scope)] = true
}

func consentKey(userID, clientID, scope string) string {
	return userID + "\x00" + clientID + "\x00" + scope
}

func ImpersonatesClient(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(n, "(official)") {
		return true
	}
	switch n {
	case "claude desktop", "claude", "chatgpt", "openai", "anthropic":
		return true
	default:
		return false
	}
}

func (f *Flow) StartLoop(sessionID, lane string) Loop {
	loop, _ := f.StartOrJoin(sessionID, "", lane, nil)
	return loop
}

// StartOrJoin returns the account's running loop for the lane. A second client
// joins that loop. created is false when an existing loop was joined.
// run values are copied onto a new loop. An existing loop keeps its own values.
func (f *Flow) StartOrJoin(sessionID, accountID, lane string, run map[string]string) (Loop, bool) {
	lane = NormalizeLane(lane)
	if lane == "" {
		lane = "find"
	}
	lock := f.laneLock(accountID, lane)
	lock.Lock()
	defer lock.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reconcileLocked(accountID)
	for i, loop := range f.loops {
		if loop.Status == "ended" {
			continue
		}
		if loop.Lane != lane {
			continue
		}
		if accountID != "" && loop.AccountID != accountID {
			continue
		}
		if accountID == "" && loop.SessionID != sessionID {
			continue
		}
		// A joiner keeps the loop's values, including when the loop has none.
		// Incoming RunBrief is copied only onto a loop this call creates.
		return f.loops[i], true
	}
	loop := Loop{
		ID: "loop_" + token(6), Lane: lane, SessionID: sessionID, AccountID: accountID,
		Status: "running", LastTickAt: now(), CreatedAt: now(),
		RunValues: copyStringMap(run),
	}
	f.loops = append(f.loops, loop)
	return loop, false
}

func (f *Flow) laneLock(account, lane string) *sync.Mutex {
	key := account + "\x00" + lane
	f.lanesMu.Lock()
	defer f.lanesMu.Unlock()
	if f.laneLocks == nil {
		f.laneLocks = map[string]*sync.Mutex{}
	}
	lock, ok := f.laneLocks[key]
	if !ok {
		lock = &sync.Mutex{}
		f.laneLocks[key] = lock
	}
	return lock
}

// CommitAdvance runs apply only when the loop is still at observed.
// A caller that waited through another advance gets applied=false and the
// loop as that advance left it. The stale payload is not applied.
func (f *Flow) CommitAdvance(account, lane, id string, observed int, apply func(Loop) (Loop, error)) (Loop, bool, error) {
	lock := f.laneLock(account, lane)
	lock.Lock()
	defer lock.Unlock()
	f.mu.Lock()
	idx := -1
	for i, loop := range f.loops {
		if loop.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		f.mu.Unlock()
		return Loop{}, false, errors.New("loop not found")
	}
	current := f.loops[idx]
	if current.AdvanceGen != observed {
		f.mu.Unlock()
		return current, false, nil
	}
	f.mu.Unlock()
	next, err := apply(current)
	if err != nil {
		return current, false, err
	}
	next.AdvanceGen = observed + 1
	f.mu.Lock()
	for i, loop := range f.loops {
		if loop.ID == id {
			f.loops[i] = next
			break
		}
	}
	f.mu.Unlock()
	return next, true, nil
}

// WithLane runs fn while advances of this lane wait.
func (f *Flow) WithLane(account, lane string, fn func()) {
	lock := f.laneLock(account, lane)
	lock.Lock()
	defer lock.Unlock()
	fn()
}

// MergeAccountLoops adds persisted loops this process does not have, then
// keeps the newer running loop in each lane and ends the older one.
func (f *Flow) MergeAccountLoops(accountID string, incoming []Loop) {
	f.mu.Lock()
	defer f.mu.Unlock()
	have := map[string]bool{}
	for _, loop := range f.loops {
		have[loop.ID] = true
	}
	for _, loop := range incoming {
		if loop.ID == "" || have[loop.ID] {
			continue
		}
		if loop.AccountID == "" {
			loop.AccountID = accountID
		}
		if loop.AccountID != accountID {
			continue
		}
		f.loops = append(f.loops, loop)
		have[loop.ID] = true
	}
	f.reconcileLocked(accountID)
}

func (f *Flow) AccountLoops(accountID string) []Loop {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Loop
	for _, loop := range f.loops {
		if loop.AccountID == accountID {
			out = append(out, loop)
		}
	}
	if out == nil {
		out = []Loop{}
	}
	return out
}

func (f *Flow) reconcileLocked(accountID string) {
	type key struct {
		account string
		lane    string
	}
	best := map[key]int{}
	for i, loop := range f.loops {
		if loop.Status == "ended" || loop.AccountID == "" || loop.Lane == "" {
			continue
		}
		if accountID != "" && loop.AccountID != accountID {
			continue
		}
		k := key{loop.AccountID, loop.Lane}
		j, ok := best[k]
		if !ok || newerLoop(loop, f.loops[j]) {
			if ok {
				f.loops[j].Status = "ended"
			}
			best[k] = i
			continue
		}
		f.loops[i].Status = "ended"
	}
}

func newerLoop(a, b Loop) bool {
	if a.CreatedAt != b.CreatedAt {
		return a.CreatedAt > b.CreatedAt
	}
	return a.ID > b.ID
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (f *Flow) LoopByID(id string) (Loop, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, loop := range f.loops {
		if loop.ID == id {
			return loop, true
		}
	}
	return Loop{}, false
}

func (f *Flow) SaveLoop(loop Loop) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.loops {
		if f.loops[i].ID == loop.ID {
			f.loops[i] = loop
			return
		}
	}
	f.loops = append(f.loops, loop)
}

func (f *Flow) Loops(sessionID string) []Loop {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Loop
	for _, loop := range f.loops {
		if loop.SessionID == sessionID {
			out = append(out, loop)
		}
	}
	if out == nil {
		out = []Loop{}
	}
	return out
}

func (f *Flow) SetLoopStatus(id, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.loops {
		if f.loops[i].ID == id {
			f.loops[i].Status = status
		}
	}
}

func (f *Flow) PublicGrants(accountID string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, grant := range f.grants {
		if grant.AccountID != accountID || grant.RevokedAt != "" {
			continue
		}
		var named []AgentIdentity
		for _, a := range f.agents {
			if a.GrantID == grant.ID {
				named = append(named, a)
			}
		}
		item := map[string]any{"id": grant.ID, "client_name": grant.ClientName, "scope": grant.Scope, "shared": len(named) > 1, "agents": named, "last_used_at": grant.LastUsedAt}
		if grant.SessionID != "" {
			if session, ok := f.sessions[grant.SessionID]; ok {
				item["session"] = map[string]any{"id": session.ID, "label": session.Label, "lanes": session.Lanes, "status": session.Status, "track": session.Track}
			}
		}
		out = append(out, item)
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out
}

func (f *Flow) Revoke(accountID, grantID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	grant, ok := f.grants[grantID]
	if !ok || grant.AccountID != accountID {
		return false
	}
	grant.RevokedAt = now()
	f.grants[grantID] = grant
	f.persistGrant(grant)
	return true
}

func (f *Flow) MarshalSession(session AgentSession) []byte {
	body, _ := json.Marshal(session)
	return body
}

func token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sha(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }
