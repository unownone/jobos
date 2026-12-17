package agentflow

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

const (
	AccessTTL  = 10 * time.Minute
	RefreshTTL = 30 * 24 * time.Hour
	LiveWindow = 10 * time.Minute
)

type Backend interface {
	SaveClient(Client) error
	ListClients() ([]Client, error)
	SaveCode(Code) error
	ListCodes() ([]Code, error)
	SaveGrant(Grant) error
	ListGrants() ([]Grant, error)
	SaveSpent(grantID, hash string) error
	ListSpent() (map[string][]string, error)
	SaveAgent(AgentIdentity) error
	ListAgents() ([]AgentIdentity, error)
}

type AgentIdentity struct {
	GrantID    string          `json:"grant_id"`
	Name       string          `json:"name"`
	Track      string          `json:"track,omitempty"`
	Meta       json.RawMessage `json:"meta,omitempty"`
	LastSeen   string          `json:"last_seen,omitempty"`
	LastWorkAt string          `json:"last_work_at,omitempty"`
}

func (f *Flow) SetBackend(b Backend) {
	f.mu.Lock()
	f.backend = b
	f.mu.Unlock()
}

func (f *Flow) Load(ctx context.Context) error {
	_ = ctx
	f.mu.Lock()
	b := f.backend
	f.mu.Unlock()
	if b == nil {
		return nil
	}
	clients, err := b.ListClients()
	if err != nil {
		return err
	}
	codes, err := b.ListCodes()
	if err != nil {
		return err
	}
	grants, err := b.ListGrants()
	if err != nil {
		return err
	}
	spent, err := b.ListSpent()
	if err != nil {
		return err
	}
	agents, err := b.ListAgents()
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range clients {
		f.clients[c.ID] = c
	}
	for _, c := range codes {
		f.codes[c.Hash] = c
	}
	for _, g := range grants {
		f.grants[g.ID] = g
	}
	for grantID, hashes := range spent {
		if f.spent[grantID] == nil {
			f.spent[grantID] = map[string]bool{}
		}
		for _, hash := range hashes {
			f.spent[grantID][hash] = true
		}
	}
	sort.SliceStable(agents, func(i, j int) bool {
		if agents[i].LastSeen == agents[j].LastSeen {
			return agents[i].Name < agents[j].Name
		}
		return agents[i].LastSeen > agents[j].LastSeen
	})
	for _, a := range agents {
		// Old versions stored one identity per caller-supplied name. Fold those
		// rows into the grant's single controller identity in memory; keep the
		// source rows untouched for compatibility and auditability.
		key := controllerKey(a.GrantID)
		prior := f.agents[key]
		// Preserve the first meaningful legacy display name when collapsing
		// old per-name rows. The canonical map key is independent of this label.
		if prior.Name == "" || prior.Name == "controller" {
			if a.Name == "" || a.Name == "controller" {
				a.Name = prior.Name
			}
		} else {
			a.Name = prior.Name
		}
		if a.LastSeen < prior.LastSeen {
			a.Track = prior.Track
			a.Meta = prior.Meta
			a.LastSeen = prior.LastSeen
		}
		if a.LastWorkAt < prior.LastWorkAt {
			a.LastWorkAt = prior.LastWorkAt
		}
		if a.Track == "" {
			a.Track = prior.Track
		}
		if len(a.Meta) == 0 {
			a.Meta = prior.Meta
		}
		f.agents[key] = a
	}
	return nil
}

func (f *Flow) persistClient(c Client) error {
	if f.backend != nil {
		return f.backend.SaveClient(c)
	}
	return nil
}

func (f *Flow) persistCode(c Code) error {
	if f.backend != nil {
		return f.backend.SaveCode(c)
	}
	return nil
}

func (f *Flow) persistGrant(g Grant) error {
	if f.backend != nil {
		return f.backend.SaveGrant(g)
	}
	return nil
}

func (f *Flow) persistSpent(grantID, hash string) {
	if f.backend != nil {
		_ = f.backend.SaveSpent(grantID, hash)
	}
}

func (f *Flow) persistAgent(a AgentIdentity) {
	if f.backend != nil {
		_ = f.backend.SaveAgent(a)
	}
}

func AutoApproveRedirect(uri string) bool {
	return RedirectURIAllowed(uri) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(uri)), "https://")
}

func (f *Flow) Identify(grantID, name, track string, meta json.RawMessage) AgentIdentity {
	name = strings.TrimSpace(name)
	if len(name) > 120 {
		name = name[:120]
	}
	if name == "" {
		name = "agent"
	}
	track = strings.TrimSpace(track)
	f.mu.Lock()
	defer f.mu.Unlock()
	key := controllerKey(grantID)
	row := f.agents[key]
	row.GrantID = grantID
	if row.Name == "" || row.Name == "controller" {
		row.Name = name
	}
	if track != "" {
		row.Track = track
	}
	if len(meta) > 0 {
		row.Meta = meta
	}
	row.LastSeen = now()
	f.agents[key] = row
	f.persistAgent(row)
	return row
}

func (f *Flow) TouchAgent(grantID, name string, work bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := controllerKey(grantID)
	row := f.agents[key]
	if row.Name == "" || row.Name == "controller" {
		row.GrantID = grantID
		row.Name = name
	}
	row.LastSeen = now()
	if work {
		row.LastWorkAt = now()
	}
	f.agents[key] = row
	f.persistAgent(row)
}

func controllerKey(grantID string) string { return grantID + "\x00controller" }

func (f *Flow) Agents(grantID string) []AgentIdentity {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []AgentIdentity
	for _, a := range f.agents {
		if a.GrantID == grantID {
			out = append(out, a)
		}
	}
	return out
}

func (f *Flow) Shared(grantID string) bool {
	return false
}

func (f *Flow) LiveStatus(accountID string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	cutoff := time.Now().UTC().Add(-LiveWindow).Format(time.RFC3339)
	connections := 0
	working := 0
	var grants []map[string]any
	for _, grant := range f.grants {
		if grant.AccountID != accountID || grant.RevokedAt != "" {
			continue
		}
		if grant.RefreshExpiresAt < now() {
			continue
		}
		live := grant.LastUsedAt >= cutoff
		if live {
			connections++
		}
		controller := f.controllerLocked(grant, cutoff)
		worked, _ := controller["working"].(bool)
		if live && worked {
			working++
		}
		item := map[string]any{
			"id": grant.ID, "name": grant.ClientName, "client_name": grant.ClientName,
			"scope": grant.Scope, "last_used_at": grant.LastUsedAt, "refresh_expires_at": grant.RefreshExpiresAt,
			"live": live, "agents": []map[string]any{controller},
		}
		if grant.SessionID != "" {
			if session, ok := f.sessions[grant.SessionID]; ok {
				sess := map[string]any{"id": session.ID, "label": session.Label, "lanes": session.Lanes, "status": session.Status, "track": session.Track, "agent_name": session.AgentName}
				var current Loop
				for _, loop := range f.loops {
					if loop.SessionID != session.ID || loop.Status == "ended" {
						continue
					}
					if current.ID == "" || loop.LastTickAt >= current.LastTickAt {
						current = loop
					}
				}
				if current.ID != "" {
					sess["loop"] = map[string]any{
						"id": current.ID, "lane": current.Lane, "status": current.Status,
						"note": current.Note, "job_ids": current.JobIDs,
					}
				}
				item["session"] = sess
			}
		}
		grants = append(grants, item)
	}
	if grants == nil {
		grants = []map[string]any{}
	}
	return map[string]any{"connections": connections, "working": working, "grants": grants}
}

// Controllers returns one public controller summary for each active grant.
// It deliberately omits OAuth hashes, tokens, user IDs, and client secrets.
func (f *Flow) Controllers(accountID string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	cutoff := time.Now().UTC().Add(-LiveWindow).Format(time.RFC3339)
	out := []map[string]any{}
	for _, grant := range f.grants {
		if grant.AccountID != accountID || grant.RevokedAt != "" || grant.RefreshExpiresAt < now() {
			continue
		}
		out = append(out, f.controllerLocked(grant, cutoff))
	}
	return out
}

func (f *Flow) controllerLocked(grant Grant, cutoff string) map[string]any {
	agent := f.agents[controllerKey(grant.ID)]
	live := grant.LastUsedAt >= cutoff
	working := live && agent.LastWorkAt >= cutoff
	name := agent.Name
	if name == "" || name == "controller" {
		name = grant.ClientName
	}
	item := map[string]any{
		"id": grant.ID, "name": name, "client_name": grant.ClientName, "live": live, "working": working,
		"last_used_at": grant.LastUsedAt, "track": agent.Track,
		"lanes": []string{}, "capabilities": Capabilities{}, "loops": []Loop{}, "uses": []Use{},
		"session_id": grant.SessionID,
	}

	if session, ok := f.sessions[grant.SessionID]; ok {
		item["lanes"] = session.Lanes
		item["capabilities"] = session.Capabilities
		item["track"] = session.Track
		for _, loop := range f.loops {
			if loop.SessionID == session.ID {
				item["loops"] = append(item["loops"].([]Loop), loop)
			}
		}
		seen := map[string]bool{}
		for i := len(f.uses) - 1; i >= 0; i-- {
			use := f.uses[i]
			key := use.Kind + "\x00" + use.Name
			if use.SessionID == session.ID && !seen[key] {
				seen[key] = true
				item["uses"] = append(item["uses"].([]Use), use)
			}
		}
	}
	if agent.Track != "" && item["track"] == "" {
		item["track"] = agent.Track
	}
	return item
}
