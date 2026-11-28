package store

import (
	"context"
	"strings"
)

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
