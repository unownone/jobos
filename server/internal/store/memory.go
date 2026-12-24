package store

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Memory struct {
	pushKey      []byte
	alerts       map[string]Alert
	permits      map[string]bool
	workflows    map[string][]byte
	mu           sync.Mutex
	accounts     map[string]Account
	userByName   map[string]string
	adminByAcc   map[string]string
	users        map[string]User
	sessions     map[string]Session
	sessByHash   map[string]string
	keys         map[string]APIKey
	keyByHash    map[string]string
	invites      map[string]Invite
	jobs         map[string]Job
	tagDefs      map[string]TagDefinition
	events       []Event
	eventSeq     int64
	queue        map[string]QueueItem
	people       map[string]Person
	memory       map[string]MemoryItem
	messages     map[string]Message
	skills       map[string]Skill
	skillUses    map[string]SkillUse
	mcps         map[string]MCP
	records      map[string]Recording
	presence     map[string]Presence
	burns        []Burn
	burnSeq      int64
	peers        map[string]Peer
	tasks        []Task
	kv           map[string]string
	oauthClients map[string]OAuthClient
	oauthCodes   map[string]OAuthCode
	oauthGrants  map[string]OAuthGrant
	oauthSpent   []OAuthSpent
	oauthAgents  map[string]OAuthAgent
	firebase     map[string]string
}

func NewMemory() *Memory {
	return &Memory{
		accounts:     map[string]Account{},
		userByName:   map[string]string{},
		adminByAcc:   map[string]string{},
		users:        map[string]User{},
		sessions:     map[string]Session{},
		sessByHash:   map[string]string{},
		keys:         map[string]APIKey{},
		keyByHash:    map[string]string{},
		invites:      map[string]Invite{},
		jobs:         map[string]Job{},
		tagDefs:      map[string]TagDefinition{},
		queue:        map[string]QueueItem{},
		people:       map[string]Person{},
		memory:       map[string]MemoryItem{},
		messages:     map[string]Message{},
		skills:       map[string]Skill{},
		skillUses:    map[string]SkillUse{},
		mcps:         map[string]MCP{},
		records:      map[string]Recording{},
		presence:     map[string]Presence{},
		peers:        map[string]Peer{},
		kv:           map[string]string{},
		oauthClients: map[string]OAuthClient{},
		oauthCodes:   map[string]OAuthCode{},
		oauthGrants:  map[string]OAuthGrant{},
		oauthAgents:  map[string]OAuthAgent{},
		firebase:     map[string]string{},
	}
}

func (m *Memory) Name() string { return "memory" }

func (m *Memory) FirebaseUser(ctx context.Context, uid string) (Account, User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.firebase[uid]
	if !ok {
		return Account{}, User{}, ErrNotFound
	}
	u, ok := m.users[id]
	if !ok {
		return Account{}, User{}, ErrNotFound
	}
	a, ok := m.accounts[u.AccountID]
	if !ok {
		return Account{}, User{}, ErrNotFound
	}
	return a, u, nil
}
func (m *Memory) FirebaseLinked(ctx context.Context, userID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.firebase {
		if id == userID {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) FirebaseUID(ctx context.Context, userID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for uid, id := range m.firebase {
		if id == userID {
			return uid, nil
		}
	}
	return "", ErrNotFound
}
func (m *Memory) LinkFirebase(ctx context.Context, userID, uid, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return ErrNotFound
	}
	if _, ok := m.firebase[uid]; ok {
		return ErrConflict
	}
	for _, other := range m.users {
		if other.ID != userID && strings.EqualFold(other.Email, email) && email != "" {
			return ErrConflict
		}
	}
	for _, id := range m.firebase {
		if id == userID {
			return ErrConflict
		}
	}
	m.firebase[uid] = userID
	u.Email = email
	m.users[userID] = u
	return nil
}
func (m *Memory) CreateFirebaseAccount(ctx context.Context, a Account, u User, uid string, openSignup bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !openSignup && len(m.accounts) > 0 {
		return ErrSignupClosed
	}

	if _, ok := m.userByName[strings.ToLower(a.Username)]; ok {
		return ErrConflict
	}
	if _, ok := m.accounts[a.ID]; ok {
		return ErrConflict
	}
	if _, ok := m.users[u.ID]; ok {
		return ErrConflict
	}
	if _, ok := m.firebase[uid]; ok {
		return ErrConflict
	}
	for _, other := range m.users {
		if u.Email != "" && strings.EqualFold(other.Email, u.Email) {
			return ErrConflict
		}
	}
	a.PasswordHash = ""
	u.PasswordHash = ""
	m.accounts[a.ID] = a
	m.users[u.ID] = u
	m.userByName[strings.ToLower(a.Username)] = u.ID
	m.adminByAcc[a.ID] = u.ID
	m.firebase[uid] = u.ID
	return nil
}
func (m *Memory) Ping(context.Context) error { return nil }
func (m *Memory) Close() error               { return nil }

func jobKey(account, id string) string { return account + "\x00" + id }

func (m *Memory) CreateAccount(_ context.Context, a Account, admin User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	name := strings.ToLower(a.Username)
	if _, ok := m.userByName[name]; ok {
		return ErrConflict
	}
	m.accounts[a.ID] = a
	m.users[admin.ID] = admin
	m.userByName[name] = admin.ID
	m.adminByAcc[a.ID] = admin.ID
	return nil
}

func (m *Memory) AccountByUsername(_ context.Context, username string) (Account, User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	uid, ok := m.userByName[strings.ToLower(username)]
	if !ok {
		return Account{}, User{}, ErrNotFound
	}
	u := m.users[uid]
	a, ok := m.accounts[u.AccountID]
	if !ok {
		return Account{}, User{}, ErrNotFound
	}
	return a, u, nil
}

func (m *Memory) Account(_ context.Context, id string) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[id]
	if !ok {
		return Account{}, ErrNotFound
	}
	return a, nil
}

func (m *Memory) CreateUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[u.ID]; ok {
		return ErrConflict
	}
	m.users[u.ID] = u
	return nil
}

func (m *Memory) User(_ context.Context, id string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *Memory) UserByEmail(_ context.Context, email string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := strings.ToLower(strings.TrimSpace(email))
	if want == "" {
		return User{}, ErrNotFound
	}
	for _, u := range m.users {
		if strings.ToLower(strings.TrimSpace(u.Email)) == want {
			return u, nil
		}
	}
	return User{}, ErrNotFound
}

func (m *Memory) FirstAdmin(_ context.Context) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found User
	ok := false
	for _, u := range m.users {
		if u.Kind != "admin" || u.DisabledAt != "" {
			continue
		}
		if !ok || u.CreatedAt < found.CreatedAt {
			found = u
			ok = true
		}
	}
	if !ok {
		return User{}, ErrNotFound
	}
	return found, nil
}

func (m *Memory) ListUsers(_ context.Context, accountID, kind, track string) ([]User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []User
	for _, u := range m.users {
		if u.AccountID != accountID {
			continue
		}
		if kind != "" && u.Kind != kind {
			continue
		}
		if track != "" && u.Track != track {
			continue
		}
		out = append(out, u)
	}
	return out, nil
}

func (m *Memory) SaveUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[u.ID]; !ok {
		return ErrNotFound
	}
	m.users[u.ID] = u
	return nil
}

func (m *Memory) CreateSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
	m.sessByHash[s.TokenHash] = s.ID
	return nil
}

func (m *Memory) SessionByHash(_ context.Context, hash string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.sessByHash[hash]
	if !ok {
		return Session{}, ErrNotFound
	}
	return m.sessions[id], nil
}

func (m *Memory) SaveSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.sessions[s.ID]
	if !ok {
		return ErrNotFound
	}
	cur.ExpiresAt = s.ExpiresAt
	cur.LastSeen = s.LastSeen
	m.sessions[s.ID] = cur
	return nil
}

func (m *Memory) DeleteSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil
	}
	delete(m.sessByHash, s.TokenHash)
	delete(m.sessions, id)
	delete(m.alerts, id)
	return nil
}

func (m *Memory) CreateAPIKey(_ context.Context, k APIKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keys[k.ID] = k
	m.keyByHash[k.KeyHash] = k.ID
	return nil
}

func (m *Memory) APIKeyByHash(_ context.Context, hash string) (APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.keyByHash[hash]
	if !ok {
		return APIKey{}, ErrNotFound
	}
	return m.keys[id], nil
}

func (m *Memory) RevokeUserKeys(_ context.Context, userID string, at string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, k := range m.keys {
		if k.UserID == userID && k.RevokedAt == "" {
			k.RevokedAt = at
			m.keys[id] = k
		}
	}
	return nil
}

func (m *Memory) CreateInvite(_ context.Context, inv Invite) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invites[inv.ID] = inv
	return nil
}

func (m *Memory) Invite(_ context.Context, id string) (Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[id]
	if !ok {
		return Invite{}, ErrNotFound
	}
	return inv, nil
}

func (m *Memory) ListInvites(_ context.Context, accountID string) ([]Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Invite
	for _, inv := range m.invites {
		if inv.AccountID == accountID {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (m *Memory) SaveInvite(_ context.Context, inv Invite) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.invites[inv.ID]; !ok {
		return ErrNotFound
	}
	m.invites[inv.ID] = inv
	return nil
}

func (m *Memory) SaveJob(_ context.Context, j Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j.SetExpiry(time.Now())
	m.jobs[jobKey(j.AccountID, j.ID)] = j
	return nil
}

func (m *Memory) Job(_ context.Context, accountID, id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobKey(accountID, id)]
	if !ok {
		return Job{}, ErrNotFound
	}
	j.Refresh(time.Now())
	return j, nil
}

func matchJob(j Job, f JobFilter) bool {
	if f.ExpiryAfter != "" && j.ExpiresAt <= f.ExpiryAfter || f.ExpiryUntil != "" && j.ExpiresAt > f.ExpiryUntil {
		return false
	}
	if f.Tag != "" {
		found := false
		for _, t := range j.Tags {
			if t.Name == f.Tag {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if j.AccountID != f.AccountID {
		return false
	}
	if f.Status != "" && j.Status != f.Status {
		return false
	}
	if f.Stopped != nil && j.Stopped != *f.Stopped {
		return false
	}
	if f.ApplyKind != "" && j.ApplyKind != f.ApplyKind {
		return false
	}
	if f.ApplyURL != "" && j.ApplyURL != f.ApplyURL {
		return false
	}
	if len(f.IDs) > 0 {
		ok := false
		for _, id := range f.IDs {
			if j.ID == id {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if f.Location != "" && !strings.Contains(strings.ToLower(j.Location), strings.ToLower(f.Location)) {
		return false
	}
	if f.Company != "" && !strings.Contains(strings.ToLower(j.Company), strings.ToLower(f.Company)) {
		return false
	}
	if f.Remote != "" && !strings.EqualFold(j.Remote, f.Remote) {
		return false
	}
	if f.HasPay != nil && *f.HasPay != (strings.TrimSpace(j.Pay) != "") {
		return false
	}
	if f.ScoreMin != nil && (j.Score == nil || *j.Score < *f.ScoreMin) {
		return false
	}
	if f.ScoreMax != nil && (j.Score == nil || *j.Score > *f.ScoreMax) {
		return false
	}
	if len(f.Lane) > 0 {
		ok := false
		for _, s := range f.Lane {
			if j.Status == s {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(f.Q)); q != "" {
		blob := strings.ToLower(j.Company + " " + j.Title + " " + j.Location + " " + j.Notes)
		if !strings.Contains(blob, q) {
			return false
		}
	}
	return true
}

func (m *Memory) ListJobs(_ context.Context, f JobFilter) ([]Job, int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var automatic *JobFilter
	if f.Board != "" {
		rules := m.tagDefs[jobKey(f.AccountID, f.Board)].Board
		if rules == nil {
			return nil, 0, 0, ErrBoardNotFound
		}
		if *rules != (BoardRules{}) {
			automatic = &JobFilter{AccountID: f.AccountID, Q: rules.Q, Status: rules.Status, Tag: rules.Tag, Stopped: rules.Stopped}
		}
	}
	var matched []Job
	total := 0
	for _, j := range m.jobs {
		if j.AccountID != f.AccountID {
			continue
		}
		total++
		if f.Board != "" && !matchJob(j, JobFilter{AccountID: f.AccountID, Tag: f.Board}) && (automatic == nil || !matchJob(j, *automatic)) {
			continue
		}
		if matchJob(j, f) {
			j.Refresh(time.Now())
			matched = append(matched, j)
		}
	}
	start := f.Offset
	if start < 0 {
		start = 0
	}
	if start > len(matched) {
		start = len(matched)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if f.SortTag != "" {
			return tagSortLess(matched[i], matched[j], f.SortTag, strings.EqualFold(f.Dir, "asc"))
		}
		less := jobSortLess(matched[i], matched[j], f.Sort)
		if strings.EqualFold(f.Dir, "asc") {
			return less
		}
		if jobSortKey(matched[i], f.Sort) == jobSortKey(matched[j], f.Sort) {
			return matched[i].ID > matched[j].ID
		}
		return !less
	})
	end := len(matched)
	if f.Limit > 0 && start+f.Limit < end {
		end = start + f.Limit
	}
	return append([]Job(nil), matched[start:end]...), len(matched), total, nil
}

func jobSortKey(j Job, sortKey string) string {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "company":
		return strings.ToLower(j.Company)
	case "title":
		return strings.ToLower(j.Title)
	case "status":
		return j.Status
	case "expires_at":
		return j.ExpiresAt
	case "posted_at":
		// Empty string is less than an ISO timestamp, so DESC puts dated rows first.
		return j.PostedAt
	default:
		return j.UpdatedAt
	}
}

func jobSortLess(a, b Job, sortKey string) bool {
	ak, bk := jobSortKey(a, sortKey), jobSortKey(b, sortKey)
	if ak == bk {
		return a.ID > b.ID
	}
	return ak < bk
}

func (m *Memory) DeleteJob(_ context.Context, accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobKey(accountID, id)
	if _, ok := m.jobs[key]; !ok {
		return ErrNotFound
	}
	delete(m.jobs, key)
	for key, p := range m.people {
		if p.AccountID != accountID {
			continue
		}
		if p.JobID == id {
			p.JobID = ""
			if len(p.OtherJobIDs) > 0 {
				p.JobID, p.OtherJobIDs = p.OtherJobIDs[0], p.OtherJobIDs[1:]
			}
		} else if i := slices.Index(p.OtherJobIDs, id); i >= 0 {
			p.OtherJobIDs = slices.Delete(slices.Clone(p.OtherJobIDs), i, i+1)
		} else {
			continue
		}
		m.people[key] = p
	}
	return nil
}

func (m *Memory) FindDuplicate(_ context.Context, accountID, applyURL, company, title, location string, req ...string) (Job, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	applyURL = strings.TrimSpace(applyURL)
	var fallback Job
	var haveFallback bool
	for _, j := range m.jobs {
		if j.AccountID == accountID && len(req) > 0 && req[0] != "" && j.ReqID != "" {
			if strings.EqualFold(j.Company, company) && j.ReqID == req[0] {
				return j, true, nil
			}
			continue
		}
		if j.AccountID != accountID || !sameRequisition(j, applyURL, company, title, location) {
			continue
		}
		if applyURL != "" && strings.TrimSpace(j.ApplyURL) == applyURL {
			return j, true, nil
		}
		if !haveFallback {
			fallback = j
			haveFallback = true
		}
	}
	if haveFallback {
		return fallback, true, nil
	}
	return Job{}, false, nil
}

func (m *Memory) CountByStatus(ctx context.Context, accountID string) (map[string]int, error) {
	counts, err := m.AccountCounts(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return counts.JobsByStatus, nil
}

func (m *Memory) AccountCounts(_ context.Context, accountID string) (AccountCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := AccountCounts{JobsByStatus: map[string]int{}}
	for _, j := range m.jobs {
		if j.AccountID != accountID {
			continue
		}
		out.JobsTotal++
		out.JobsByStatus[j.Status]++
		if j.Stopped {
			out.JobsStopped++
		}
	}
	for _, item := range m.queue {
		if item.AccountID != accountID {
			continue
		}
		switch item.Status {
		case "open":
			out.QueueOpen++
		case "claimed":
			out.QueueClaimed++
		}
	}
	for _, s := range m.skills {
		if SkillVisibleToAccount(s, accountID) {
			out.Skills++
		}
	}
	for _, item := range m.mcps {
		if item.AccountID == accountID || item.AccountID == "shared" {
			out.MCPs++
		}
	}
	for _, item := range m.memory {
		if item.AccountID == accountID {
			out.Memory++
		}
	}
	return out, nil
}

func (m *Memory) AddEvent(_ context.Context, e Event) (Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addEventLocked(e), nil
}

func (m *Memory) addEventLocked(e Event) Event {
	m.eventSeq++
	e.ID = m.eventSeq
	m.events = append(m.events, e)
	return e
}

func (m *Memory) ListEvents(_ context.Context, accountID, jobID string, limit int) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Event
	for i := len(m.events) - 1; i >= 0; i-- {
		e := m.events[i]
		if e.AccountID != accountID {
			continue
		}
		if jobID != "" && e.JobID != jobID {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) SaveQueue(_ context.Context, q QueueItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue[q.AccountID+"\x00"+q.ID] = q
	return nil
}

func (m *Memory) QueueByID(_ context.Context, accountID, id string) (QueueItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.queue[accountID+"\x00"+id]
	if !ok {
		return QueueItem{}, ErrNotFound
	}
	return q, nil
}

func (m *Memory) QueueByDedupe(_ context.Context, accountID, key string) (QueueItem, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, q := range m.queue {
		if q.AccountID == accountID && q.DedupeKey == key {
			return q, true, nil
		}
	}
	return QueueItem{}, false, nil
}

func (m *Memory) ClaimQueue(_ context.Context, accountID, who string, kinds []string, now, leaseUntil string) (QueueItem, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	allow := map[string]bool{}
	for _, k := range kinds {
		allow[k] = true
	}
	var pick *QueueItem
	for _, q := range m.queue {
		if j := m.jobs[jobKey(accountID, q.JobID)]; j.Unavailable(now) && (q.Kind != "discovery.enrich" || j.Status == "closed_expired") {
			continue
		}
		if q.Kind == "apply.ready" || q.Kind == "outreach.ready" || q.Kind == "apply.blocked_retry" {
			j, ok := m.jobs[jobKey(accountID, q.JobID)]
			if m.permits[jobKey(accountID, q.DedupeKey)] || !ok || j.Stopped || q.DedupeKey != "approved:"+q.Kind+":"+j.ID+":"+j.UpdatedAt {
				continue
			}
		}
		if q.AccountID != accountID || !allow[q.Kind] {
			continue
		}
		if q.Status != "open" && q.Status != "claimed" {
			continue
		}
		if q.Status == "claimed" && q.LeaseUntil != "" && q.LeaseUntil >= now && q.ClaimedBy == who {
			continue
		}
		if q.Status == "claimed" && q.LeaseUntil != "" && q.LeaseUntil >= now {
			continue
		}
		cp := q
		if pick == nil || cp.ID < pick.ID {
			pick = &cp
		}
	}
	if pick == nil {
		return QueueItem{}, false, nil
	}
	pick.Status = "claimed"
	pick.ClaimedBy = who
	pick.LeaseUntil = leaseUntil
	m.queue[pick.AccountID+"\x00"+pick.ID] = *pick
	return *pick, true, nil
}

func (m *Memory) ListQueue(_ context.Context, accountID, claimedBy, status string) ([]QueueItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []QueueItem
	for _, q := range m.queue {
		if q.AccountID != accountID {
			continue
		}
		if claimedBy != "" && q.ClaimedBy != claimedBy {
			continue
		}
		if status != "" && q.Status != status {
			continue
		}
		out = append(out, q)
	}
	return out, nil
}

func (m *Memory) ListQueueForJobs(_ context.Context, accountID string, jobIDs []string) ([]QueueItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(jobIDs) == 0 {
		return []QueueItem{}, nil
	}
	want := map[string]bool{}
	for _, id := range jobIDs {
		want[id] = true
	}
	var out []QueueItem
	for _, q := range m.queue {
		if q.AccountID != accountID || q.Status != "claimed" || !want[q.JobID] {
			continue
		}
		out = append(out, q)
	}
	if out == nil {
		out = []QueueItem{}
	}
	return out, nil
}

func (m *Memory) SavePerson(_ context.Context, p Person) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.people[jobKey(p.AccountID, p.ID)] = p
	return nil
}

func (m *Memory) Person(_ context.Context, accountID, id string) (Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.people[jobKey(accountID, id)]
	if !ok {
		return Person{}, ErrNotFound
	}
	return p, nil
}

func (m *Memory) ListPeople(_ context.Context, accountID, company, jobID string) ([]Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Person
	for _, p := range m.people {
		if p.AccountID != accountID {
			continue
		}
		if company != "" && !strings.EqualFold(p.Company, company) {
			continue
		}
		if jobID != "" && p.JobID != jobID && !slices.Contains(p.OtherJobIDs, jobID) {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (m *Memory) SaveMemory(_ context.Context, item MemoryItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.memory[jobKey(item.AccountID, item.ID)] = item
	return nil
}

func (m *Memory) Memory(_ context.Context, accountID, id string) (MemoryItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.memory[jobKey(accountID, id)]
	if !ok {
		return MemoryItem{}, ErrNotFound
	}
	return item, nil
}

func (m *Memory) ListMemory(_ context.Context, accountID, pod string) ([]MemoryItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MemoryItem
	for _, item := range m.memory {
		if item.AccountID != accountID {
			continue
		}
		if pod != "" && item.Pod != pod && !strings.HasPrefix(item.Pod, pod) {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func (m *Memory) DeleteMemory(_ context.Context, accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobKey(accountID, id)
	if _, ok := m.memory[key]; !ok {
		return ErrNotFound
	}
	delete(m.memory, key)
	return nil
}

func (m *Memory) SaveMessage(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages[msg.ID] = msg
	return nil
}

func (m *Memory) ListMessages(_ context.Context, accountID string, unreadOnly bool) ([]Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Message
	for _, msg := range m.messages {
		if msg.AccountID != accountID {
			continue
		}
		if unreadOnly && msg.ReadAt != "" {
			continue
		}
		out = append(out, msg)
	}
	return out, nil
}

func (m *Memory) Message(_ context.Context, accountID, id string) (Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.messages[id]
	if !ok || msg.AccountID != accountID {
		return Message{}, ErrNotFound
	}
	return msg, nil
}

func (m *Memory) SaveSkill(_ context.Context, s Skill) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	slug := strings.ToLower(strings.TrimSpace(s.Slug))
	if slug != "" {
		for id, other := range m.skills {
			if id == s.ID {
				continue
			}
			if other.AccountID == s.AccountID && other.OwnerID == s.OwnerID && strings.ToLower(other.Slug) == slug {
				return ErrConflict
			}
		}
	}
	m.skills[s.ID] = s
	return nil
}

func (m *Memory) Skill(_ context.Context, id string) (Skill, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.skills[id]
	if !ok {
		return Skill{}, ErrNotFound
	}
	return s, nil
}

func (m *Memory) ListSkills(ctx context.Context, accountID, scope, status, tag string) ([]Skill, error) {
	rows, _, err := m.ListSkillsFiltered(ctx, SkillFilter{AccountID: accountID, Scope: scope, Status: status, Tag: tag})
	return rows, err
}

func skillUseKey(accountID, skillID, agentUserID, agentLabel string) string {
	return accountID + "\x00" + skillID + "\x00" + agentUserID + "\x00" + agentLabel
}

func (m *Memory) ListSkillsFiltered(_ context.Context, f SkillFilter) ([]Skill, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(f.Query))
	var out []Skill
	for _, s := range m.skills {
		if !SkillVisibleToAccount(s, f.AccountID) {
			continue
		}
		if f.Scope != "" && s.Scope != f.Scope {
			continue
		}
		if f.Status != "" && s.Status != f.Status {
			continue
		}
		if !f.ViewerAdmin && f.ViewerUserID != "" {
			if s.Scope == "shared" {
				if s.Status != "approved" {
					continue
				}
			} else if s.OwnerID != f.ViewerUserID {
				continue
			}
		}
		if f.Tag != "" && !strings.Contains(string(s.Tags), `"`+f.Tag+`"`) {
			continue
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(s.Name), q) && !strings.Contains(strings.ToLower(s.Slug), q) {
				continue
			}
		}
		switch strings.ToLower(strings.TrimSpace(f.Used)) {
		case "used":
			if s.UseCount <= 0 {
				continue
			}
		case "unused":
			if s.UseCount > 0 {
				continue
			}
		}
		out = append(out, s)
	}
	switch f.Sort {
	case "updated":
		sortSkillsBy(out, func(a, b Skill) bool {
			if a.UpdatedAt == b.UpdatedAt {
				return a.Name < b.Name
			}
			return a.UpdatedAt > b.UpdatedAt
		})
	case "last_used":
		sortSkillsBy(out, func(a, b Skill) bool {
			if a.LastUsedAt == b.LastUsedAt {
				return a.Name < b.Name
			}
			return a.LastUsedAt > b.LastUsedAt
		})
	case "use_count":
		sortSkillsBy(out, func(a, b Skill) bool {
			if a.UseCount == b.UseCount {
				return a.Name < b.Name
			}
			return a.UseCount > b.UseCount
		})
	default:
		sortSkillsBy(out, func(a, b Skill) bool { return a.Name < b.Name })
	}
	total := len(out)
	if f.Offset > 0 {
		if f.Offset >= len(out) {
			out = nil
		} else {
			out = out[f.Offset:]
		}
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	if out == nil {
		out = []Skill{}
	}
	return out, total, nil
}

func sortSkillsBy(rows []Skill, less func(a, b Skill) bool) {
	for i := 0; i < len(rows); i++ {
		for j := i + 1; j < len(rows); j++ {
			if less(rows[j], rows[i]) {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
}

func (m *Memory) RecordSkillUse(_ context.Context, accountID, skillID, agentUserID, agentLabel, at string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if skillID == "" {
		return nil
	}
	sk, ok := m.skills[skillID]
	if !ok {
		return ErrNotFound
	}
	key := skillUseKey(accountID, skillID, agentUserID, agentLabel)
	u := m.skillUses[key]
	u.AccountID = accountID
	u.SkillID = skillID
	u.AgentUserID = agentUserID
	u.AgentLabel = agentLabel
	u.LoadCount++
	u.LastUsedAt = at
	m.skillUses[key] = u
	if sk.AccountID == accountID || sk.AccountID == "shared" || sk.AccountID == "" {
		sk.UseCount++
		sk.LastUsedAt = at
		m.skills[skillID] = sk
	}
	return nil
}

func (m *Memory) ListSkillUses(_ context.Context, accountID, skillID string) ([]SkillUse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SkillUse
	for _, u := range m.skillUses {
		if u.SkillID != skillID {
			continue
		}
		if accountID == "" || u.AccountID != accountID {
			continue
		}
		out = append(out, u)
	}
	if out == nil {
		out = []SkillUse{}
	}
	return out, nil
}

func (m *Memory) SaveMCP(_ context.Context, item MCP) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mcps[item.AccountID+"\x00"+item.ID] = item
	return nil
}

func (m *Memory) MCP(_ context.Context, accountID, idOrSlug string) (MCP, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var shared MCP
	foundShared := false
	for _, item := range m.mcps {
		if item.ID != idOrSlug && item.Slug != idOrSlug {
			continue
		}
		if item.AccountID == accountID {
			return item, nil
		}
		if item.AccountID == "shared" {
			shared = item
			foundShared = true
		}
	}
	if foundShared {
		return shared, nil
	}
	return MCP{}, ErrNotFound
}

func (m *Memory) ListMCPs(ctx context.Context, accountID string) ([]MCP, error) {
	rows, _, err := m.ListMCPsFiltered(ctx, MCPFilter{AccountID: accountID})
	return rows, err
}

func (m *Memory) ListMCPsFiltered(_ context.Context, f MCPFilter) ([]MCP, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(f.Query))
	var out []MCP
	for _, item := range m.mcps {
		if item.AccountID != f.AccountID && item.AccountID != "shared" {
			continue
		}
		if f.Status != "" && item.Status != f.Status {
			continue
		}
		if f.Kind != "" && item.Kind != f.Kind {
			continue
		}
		if q != "" {
			hay := strings.ToLower(item.Name + " " + item.Slug + " " + item.ID + " " + item.Source)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	total := len(out)
	if f.Offset > 0 {
		if f.Offset >= len(out) {
			out = nil
		} else {
			out = out[f.Offset:]
		}
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	if out == nil {
		out = []MCP{}
	}
	return out, total, nil
}

func (m *Memory) SaveRecording(_ context.Context, r Recording) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records[r.ID] = r
	return nil
}

func (m *Memory) Recording(_ context.Context, id string) (Recording, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[id]
	if !ok {
		return Recording{}, ErrNotFound
	}
	return r, nil
}

func (m *Memory) ListRecordings(_ context.Context, accountID, status string) ([]Recording, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Recording
	for _, r := range m.records {
		if r.AccountID != accountID {
			continue
		}
		if status != "" && r.Status != status {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *Memory) SavePresence(_ context.Context, p Presence) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.presence[p.AccountID+"\x00"+p.UserID] = p
	return nil
}

func (m *Memory) ListPresence(_ context.Context, accountID string) ([]Presence, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Presence
	for _, p := range m.presence {
		if p.AccountID == accountID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *Memory) AddBurn(_ context.Context, b Burn) (Burn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.burnSeq++
	b.ID = m.burnSeq
	m.burns = append(m.burns, b)
	return b, nil
}

func (m *Memory) ListBurns(_ context.Context, accountID string, limit int) ([]Burn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Burn
	for i := len(m.burns) - 1; i >= 0; i-- {
		if m.burns[i].AccountID != accountID {
			continue
		}
		out = append(out, m.burns[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) SavePeer(_ context.Context, p Peer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.peers[p.ID] = p
	return nil
}

func (m *Memory) ListPeers(_ context.Context, accountID string) ([]Peer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Peer
	for _, p := range m.peers {
		if p.AccountID == accountID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *Memory) SaveTask(_ context.Context, t Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, existing := range m.tasks {
		if existing.ID == t.ID {
			m.tasks[i] = t
			return nil
		}
	}
	m.tasks = append(m.tasks, t)
	return nil
}

func (m *Memory) Task(_ context.Context, accountID, id string) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tasks {
		if t.AccountID == accountID && t.ID == id {
			return t, nil
		}
	}
	return Task{}, ErrNotFound
}

func (m *Memory) ListTasks(_ context.Context, accountID string, limit int) ([]Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	var out []Task
	for i := len(m.tasks) - 1; i >= 0 && len(out) < limit; i-- {
		if m.tasks[i].AccountID == accountID {
			out = append(out, m.tasks[i])
		}
	}
	return out, nil
}

func (m *Memory) PutKV(_ context.Context, key, value, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.kv[key] = value
	return nil
}

func (m *Memory) GetKV(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.kv[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (m *Memory) FocusEvents(ctx context.Context, accountID, jobID string) ([]Event, error) {
	events, err := m.ListEvents(ctx, accountID, "", 0)
	if jobID == "" {
		return events, err
	}
	out := events[:0]
	for _, e := range events {
		if e.JobID == jobID || e.Action == "focus.timing" {
			out = append(out, e)
		}
	}
	return out, err
}

func (m *Memory) ControllerEvents(_ context.Context, accountID, grantID, since string) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Event
	for i := len(m.events) - 1; i >= 0; i-- {
		e := m.events[i]
		if e.AccountID == accountID && e.Action == "controller."+grantID && (len(out) < 100 || e.Note == "report_worker" && e.TS >= since) {
			out = append(out, e)
		}
	}
	return out, nil
}
