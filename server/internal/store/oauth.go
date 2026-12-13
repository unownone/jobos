package store

import (
	"context"
	"strings"
)

func (m *Memory) OAuthClient(_ context.Context, id string) (OAuthClient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	client, ok := m.oauthClients[id]
	if !ok {
		return OAuthClient{}, ErrNotFound
	}
	return client, nil
}

func (m *Memory) ConsumeOAuthCode(_ context.Context, hash, at string) (OAuthCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	code, ok := m.oauthCodes[hash]
	if !ok || code.UsedAt != "" || code.ExpiresAt < at {
		return OAuthCode{}, ErrNotFound
	}
	code.UsedAt = at
	m.oauthCodes[hash] = code
	return code, nil
}

func (m *Memory) OAuthGrantByAccessHash(_ context.Context, hash, at string) (OAuthGrant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, grant := range m.oauthGrants {
		if grant.AccessHash != hash {
			continue
		}
		if grant.RevokedAt != "" || grant.AccessExpiresAt < at {
			return OAuthGrant{}, ErrNotFound
		}
		grant.LastUsedAt = at
		m.oauthGrants[id] = grant
		return grant, nil
	}
	return OAuthGrant{}, ErrNotFound
}

func (m *Memory) RotateOAuthGrant(_ context.Context, clientID, presented string, replacement OAuthGrant, at string) (OAuthGrant, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, grant := range m.oauthGrants {
		if grant.ClientID != clientID || grant.RevokedAt != "" {
			continue
		}
		if grant.RefreshExpiresAt < at {
			continue
		}
		if grant.RefreshHash == presented {
			replacement.ID = grant.ID
			replacement.AccountID, replacement.UserID = grant.AccountID, grant.UserID
			replacement.ClientID, replacement.ClientName, replacement.Scope = grant.ClientID, grant.ClientName, grant.Scope
			replacement.SessionID = grant.SessionID
			replacement.PreviousRefreshHash = grant.RefreshHash
			m.oauthGrants[id] = replacement
			m.oauthSpent = append(m.oauthSpent, OAuthSpent{GrantID: id, Hash: grant.RefreshHash})
			return replacement, false, nil
		}
		for _, spent := range m.oauthSpent {
			if spent.GrantID == id && spent.Hash == presented {
				grant.RevokedAt = at
				m.oauthGrants[id] = grant
				return OAuthGrant{}, true, nil
			}
		}
	}
	return OAuthGrant{}, false, ErrNotFound
}

func (m *Memory) SaveOAuthClient(_ context.Context, c OAuthClient) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.oauthClients[c.ID] = c
	return nil
}

func (m *Memory) ListOAuthClients(_ context.Context) ([]OAuthClient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OAuthClient, 0, len(m.oauthClients))
	for _, c := range m.oauthClients {
		out = append(out, c)
	}
	return out, nil
}

func (m *Memory) SaveOAuthCode(_ context.Context, c OAuthCode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.oauthCodes[c.Hash] = c
	return nil
}

func (m *Memory) ListOAuthCodes(_ context.Context) ([]OAuthCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OAuthCode, 0, len(m.oauthCodes))
	for _, c := range m.oauthCodes {
		out = append(out, c)
	}
	return out, nil
}

func (m *Memory) DeleteOAuthCode(_ context.Context, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.oauthCodes, hash)
	return nil
}

func (m *Memory) SaveOAuthGrant(_ context.Context, g OAuthGrant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.oauthGrants[g.ID] = g
	return nil
}

func (m *Memory) ListOAuthGrants(_ context.Context) ([]OAuthGrant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OAuthGrant, 0, len(m.oauthGrants))
	for _, g := range m.oauthGrants {
		out = append(out, g)
	}
	return out, nil
}

func (m *Memory) SaveOAuthSpent(_ context.Context, grantID, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.oauthSpent {
		if row.GrantID == grantID && row.Hash == hash {
			return nil
		}
	}
	m.oauthSpent = append(m.oauthSpent, OAuthSpent{GrantID: grantID, Hash: hash})
	return nil
}

func (m *Memory) ListOAuthSpent(_ context.Context) ([]OAuthSpent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]OAuthSpent(nil), m.oauthSpent...), nil
}

func (m *Memory) SaveOAuthAgent(_ context.Context, a OAuthAgent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.oauthAgents[a.GrantID+"\x00"+strings.ToLower(a.Name)] = a
	return nil
}

func (m *Memory) ListOAuthAgents(_ context.Context) ([]OAuthAgent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OAuthAgent, 0, len(m.oauthAgents))
	for _, a := range m.oauthAgents {
		out = append(out, a)
	}
	return out, nil
}
