package agentflow

import (
	"context"
	"encoding/json"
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
	for _, a := range agents {
		key := a.GrantID + "\x00" + strings.ToLower(a.Name)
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
	key := grantID + "\x00" + strings.ToLower(name)
	row := f.agents[key]
	row.GrantID = grantID
	row.Name = name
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
	key := grantID + "\x00" + strings.ToLower(name)
	row := f.agents[key]
	if row.Name == "" {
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
	return len(f.Agents(grantID)) > 1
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
		if !live && grant.LastUsedAt != "" && grant.LastUsedAt < time.Now().UTC().Add(-7*24*time.Hour).Format(time.RFC3339) {
			continue
		}
		if live {
			connections++
		}
		var named []map[string]any
		worked := false
		for _, a := range f.agents {
			if a.GrantID != grant.ID {
				continue
			}
			busy := a.LastWorkAt >= cutoff
			if busy {
				worked = true
			}
			named = append(named, map[string]any{
				"name": a.Name, "track": a.Track, "last_seen": a.LastSeen, "last_work_at": a.LastWorkAt, "working": busy,
			})
		}
		if live && worked {
			working++
		}
		item := map[string]any{
			"id": grant.ID, "name": grant.ClientName, "client_name": grant.ClientName,
			"scope": grant.Scope, "last_used_at": grant.LastUsedAt, "refresh_expires_at": grant.RefreshExpiresAt,
			"live": live, "agents": named,
		}
		if grant.SessionID != "" {
			if session, ok := f.sessions[grant.SessionID]; ok {
				sess := map[string]any{"id": session.ID, "label": session.Label, "lanes": session.Lanes, "status": session.Status, "track": session.Track, "agent_name": session.AgentName}
				var current Loop
				for _, loop := range f.loops {
					if loop.Status == "ended" {
						continue
					}
					sameSession := loop.SessionID == session.ID
					sameAccount := loop.AccountID != "" && loop.AccountID == session.AccountID
					if !sameSession && !sameAccount {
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
