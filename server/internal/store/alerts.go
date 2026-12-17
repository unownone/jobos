package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// One subscription per signed-in browser. Logging out deletes the session.
type Alert struct {
	SessionID, AccountID, Endpoint, Next string
}

func (m *Memory) PushKey(_ context.Context, candidate []byte) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pushKey == nil {
		m.pushKey = candidate
	}
	return m.pushKey, nil
}
func (p *Postgres) PushKey(ctx context.Context, candidate []byte) ([]byte, error) {
	var key []byte
	err := p.pool.QueryRow(ctx, "SELECT private_key FROM web_push_key").Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		err = p.pool.QueryRow(ctx, `INSERT INTO web_push_key VALUES(true,$1) ON CONFLICT(singleton) DO UPDATE SET singleton=true RETURNING private_key`, candidate).Scan(&key)
	}
	return key, err
}

func (m *Memory) AlertEndpoint(_ context.Context, id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alerts[id].Endpoint, nil
}
func (p *Postgres) AlertEndpoint(ctx context.Context, id string) (string, error) {
	var endpoint string
	err := p.pool.QueryRow(ctx, "SELECT endpoint FROM expiry_alerts WHERE session_id=$1", id).Scan(&endpoint)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return endpoint, err
}
func (m *Memory) SetAlert(_ context.Context, id, endpoint string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if endpoint == "" {
		delete(m.alerts, id)
		return nil
	}
	sess, ok := m.sessions[id]
	if !ok {
		return ErrNotFound
	}
	if m.alerts == nil {
		m.alerts = map[string]Alert{}
	}
	for k, a := range m.alerts {
		if a.Endpoint == endpoint && k != id {
			return errors.New("already subscribed")
		}
	}
	if m.alerts[id].Endpoint != endpoint {
		m.alerts[id] = Alert{SessionID: id, AccountID: sess.AccountID, Endpoint: endpoint}
	}
	return nil
}
func (p *Postgres) SetAlert(ctx context.Context, id, endpoint string) error {
	if endpoint == "" {
		_, err := p.pool.Exec(ctx, "DELETE FROM expiry_alerts WHERE session_id=$1", id)
		return err
	}
	_, err := p.pool.Exec(ctx, `INSERT INTO expiry_alerts(session_id,endpoint) VALUES($1,$2)
 ON CONFLICT(session_id) DO UPDATE SET endpoint=excluded.endpoint,next_check='' WHERE expiry_alerts.endpoint<>excluded.endpoint`, id, endpoint)
	return err
}

// Lease checks across replicas. Only the current claimant can finish a check.
func (m *Memory) ClaimAlerts(_ context.Context, at time.Time, idle time.Duration) ([]Alert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Alert
	for id, a := range m.alerts {
		s := m.sessions[id]
		if a.Next > at.Format(time.RFC3339) || s.ExpiresAt <= at.Format(time.RFC3339) || s.LastSeen < at.Add(-idle).Format(time.RFC3339) || m.users[s.UserID].DisabledAt != "" {
			continue
		}
		a.Next = at.Add(2 * time.Minute).Format(time.RFC3339)
		m.alerts[id] = a
		out = append(out, a)
		if len(out) >= 25 {
			break
		}
	}
	return out, nil
}
func (p *Postgres) ClaimAlerts(ctx context.Context, at time.Time, idle time.Duration) ([]Alert, error) {
	rows, err := p.pool.Query(ctx, `WITH due AS (
 SELECT a.session_id,s.account_id FROM expiry_alerts a JOIN sessions s ON a.session_id=s.id JOIN users u ON s.user_id=u.id
 WHERE a.next_check<=$1 AND s.expires_at>$1 AND s.last_seen>=$2 AND u.disabled_at=''
 ORDER BY a.next_check LIMIT 25 FOR UPDATE OF a SKIP LOCKED
 ) UPDATE expiry_alerts a SET next_check=$3 FROM due d WHERE a.session_id=d.session_id
 RETURNING a.session_id,d.account_id,a.endpoint,a.next_check`, at.Format(time.RFC3339), at.Add(-idle).Format(time.RFC3339), at.Add(2*time.Minute).Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var a Alert
		if err = rows.Scan(&a.SessionID, &a.AccountID, &a.Endpoint, &a.Next); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (m *Memory) FinishAlert(_ context.Context, a Alert, next string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.alerts[a.SessionID] == a {
		if next == "" {
			delete(m.alerts, a.SessionID)
		} else {
			a.Next = next
			m.alerts[a.SessionID] = a
		}
	}
	return nil
}
func (p *Postgres) FinishAlert(ctx context.Context, a Alert, next string) error {
	where := " WHERE session_id=$1 AND endpoint=$2 AND next_check=$3"
	if next == "" {
		_, err := p.pool.Exec(ctx, "DELETE FROM expiry_alerts"+where, a.SessionID, a.Endpoint, a.Next)
		return err
	}
	_, err := p.pool.Exec(ctx, "UPDATE expiry_alerts SET next_check=$4"+where, a.SessionID, a.Endpoint, a.Next, next)
	return err
}
