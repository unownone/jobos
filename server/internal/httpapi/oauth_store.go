package httpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/unownone/jobos/server/internal/agentflow"
	"github.com/unownone/jobos/server/internal/store"
)

type flowBackend struct {
	db  store.Store
	ctx context.Context
}

func oauthNotFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return agentflow.ErrOAuthNotFound
	}
	return err
}

func (b flowBackend) FindOAuthClient(id string) (agentflow.Client, error) {
	c, err := b.db.OAuthClient(b.ctx, id)
	if err != nil {
		return agentflow.Client{}, oauthNotFound(err)
	}
	var redirects []string
	if err = json.Unmarshal(c.Redirects, &redirects); err != nil {
		return agentflow.Client{}, err
	}
	return agentflow.Client{ID: c.ID, Name: c.Name, Redirects: redirects, AuthMethod: c.AuthMethod, SecretHash: c.SecretHash, CreatedAt: c.CreatedAt}, nil
}

func (b flowBackend) ConsumeOAuthCode(hash, at string) (agentflow.Code, error) {
	c, err := b.db.ConsumeOAuthCode(b.ctx, hash, at)
	if err != nil {
		return agentflow.Code{}, oauthNotFound(err)
	}
	return agentflow.Code{Hash: c.Hash, ClientID: c.ClientID, AccountID: c.AccountID, UserID: c.UserID, Redirect: c.Redirect, Challenge: c.Challenge, Scope: c.Scope, ExpiresAt: c.ExpiresAt, UsedAt: c.UsedAt}, nil
}

func (b flowBackend) FindOAuthGrantByAccessHash(hash, at string) (agentflow.Grant, error) {
	g, err := b.db.OAuthGrantByAccessHash(b.ctx, hash, at)
	if err != nil {
		return agentflow.Grant{}, oauthNotFound(err)
	}
	return agentflow.Grant{ID: g.ID, AccountID: g.AccountID, UserID: g.UserID, ClientID: g.ClientID, ClientName: g.ClientName, Scope: g.Scope, AccessHash: g.AccessHash, RefreshHash: g.RefreshHash, PreviousRefreshHash: g.PreviousRefreshHash, AccessExpiresAt: g.AccessExpiresAt, RefreshExpiresAt: g.RefreshExpiresAt, SessionID: g.SessionID, RevokedAt: g.RevokedAt, LastUsedAt: g.LastUsedAt}, nil
}

func (b flowBackend) RotateOAuthGrant(clientID, presented string, replacement agentflow.Grant, at string) (agentflow.Grant, bool, error) {
	g, replay, err := b.db.RotateOAuthGrant(b.ctx, clientID, presented, store.OAuthGrant{AccessHash: replacement.AccessHash, RefreshHash: replacement.RefreshHash, AccessExpiresAt: replacement.AccessExpiresAt, RefreshExpiresAt: replacement.RefreshExpiresAt, LastUsedAt: replacement.LastUsedAt}, at)
	if err != nil {
		return agentflow.Grant{}, false, oauthNotFound(err)
	}
	return agentflow.Grant{ID: g.ID, AccountID: g.AccountID, UserID: g.UserID, ClientID: g.ClientID, ClientName: g.ClientName, Scope: g.Scope, AccessHash: g.AccessHash, RefreshHash: g.RefreshHash, PreviousRefreshHash: g.PreviousRefreshHash, AccessExpiresAt: g.AccessExpiresAt, RefreshExpiresAt: g.RefreshExpiresAt, SessionID: g.SessionID, RevokedAt: g.RevokedAt, LastUsedAt: g.LastUsedAt}, replay, nil
}

func (b flowBackend) SaveClient(c agentflow.Client) error {
	raw, _ := json.Marshal(c.Redirects)
	return b.db.SaveOAuthClient(b.ctx, store.OAuthClient{
		ID: c.ID, Name: c.Name, Redirects: raw, AuthMethod: c.AuthMethod, SecretHash: c.SecretHash, CreatedAt: c.CreatedAt,
	})
}

func (b flowBackend) ListClients() ([]agentflow.Client, error) {
	rows, err := b.db.ListOAuthClients(b.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agentflow.Client, 0, len(rows))
	for _, row := range rows {
		var redirects []string
		_ = json.Unmarshal(row.Redirects, &redirects)
		out = append(out, agentflow.Client{ID: row.ID, Name: row.Name, Redirects: redirects, AuthMethod: row.AuthMethod, SecretHash: row.SecretHash, CreatedAt: row.CreatedAt})
	}
	return out, nil
}

func (b flowBackend) SaveCode(c agentflow.Code) error {
	return b.db.SaveOAuthCode(b.ctx, store.OAuthCode{
		Hash: c.Hash, ClientID: c.ClientID, AccountID: c.AccountID, UserID: c.UserID, Redirect: c.Redirect,
		Challenge: c.Challenge, Scope: c.Scope, ExpiresAt: c.ExpiresAt, UsedAt: c.UsedAt,
	})
}

func (b flowBackend) ListCodes() ([]agentflow.Code, error) {
	rows, err := b.db.ListOAuthCodes(b.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agentflow.Code, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentflow.Code{
			Hash: row.Hash, ClientID: row.ClientID, AccountID: row.AccountID, UserID: row.UserID, Redirect: row.Redirect,
			Challenge: row.Challenge, Scope: row.Scope, ExpiresAt: row.ExpiresAt, UsedAt: row.UsedAt,
		})
	}
	return out, nil
}

func (b flowBackend) SaveGrant(g agentflow.Grant) error {
	return b.db.SaveOAuthGrant(b.ctx, store.OAuthGrant{
		ID: g.ID, AccountID: g.AccountID, UserID: g.UserID, ClientID: g.ClientID, ClientName: g.ClientName, Scope: g.Scope,
		AccessHash: g.AccessHash, RefreshHash: g.RefreshHash, PreviousRefreshHash: g.PreviousRefreshHash,
		AccessExpiresAt: g.AccessExpiresAt, RefreshExpiresAt: g.RefreshExpiresAt, SessionID: g.SessionID, RevokedAt: g.RevokedAt, LastUsedAt: g.LastUsedAt,
	})
}

func (b flowBackend) ListGrants() ([]agentflow.Grant, error) {
	rows, err := b.db.ListOAuthGrants(b.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agentflow.Grant, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentflow.Grant{
			ID: row.ID, AccountID: row.AccountID, UserID: row.UserID, ClientID: row.ClientID, ClientName: row.ClientName, Scope: row.Scope,
			AccessHash: row.AccessHash, RefreshHash: row.RefreshHash, PreviousRefreshHash: row.PreviousRefreshHash,
			AccessExpiresAt: row.AccessExpiresAt, RefreshExpiresAt: row.RefreshExpiresAt, SessionID: row.SessionID, RevokedAt: row.RevokedAt, LastUsedAt: row.LastUsedAt,
		})
	}
	return out, nil
}

func (b flowBackend) SaveSpent(grantID, hash string) error {
	return b.db.SaveOAuthSpent(b.ctx, grantID, hash)
}

func (b flowBackend) ListSpent() (map[string][]string, error) {
	rows, err := b.db.ListOAuthSpent(b.ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, row := range rows {
		out[row.GrantID] = append(out[row.GrantID], row.Hash)
	}
	return out, nil
}

func (b flowBackend) SaveAgent(a agentflow.AgentIdentity) error {
	return b.db.SaveOAuthAgent(b.ctx, store.OAuthAgent{
		GrantID: a.GrantID, Name: a.Name, Track: a.Track, Meta: a.Meta, LastSeen: a.LastSeen, LastWorkAt: a.LastWorkAt,
	})
}

func (b flowBackend) ListAgents() ([]agentflow.AgentIdentity, error) {
	rows, err := b.db.ListOAuthAgents(b.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agentflow.AgentIdentity, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentflow.AgentIdentity{
			GrantID: row.GrantID, Name: row.Name, Track: row.Track, Meta: row.Meta, LastSeen: row.LastSeen, LastWorkAt: row.LastWorkAt,
		})
	}
	return out, nil
}
