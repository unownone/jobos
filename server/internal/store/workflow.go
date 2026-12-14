package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// WorkflowChange receives only this account's jobs. Failed writes discard both
// decisions and job mutations. Never call back into the store while locked.
type WorkflowChange func([]byte, map[string]Job) ([]byte, []Job, error)

func (m *Memory) Workflow(_ context.Context, a string, write, load bool, fn WorkflowChange) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobs := map[string]Job{}
	if load {
		for _, j := range m.jobs {
			if j.AccountID == a {
				jobs[j.ID] = j
			}
		}
	}
	data, dirty, err := fn(m.workflows[a], jobs)
	if err != nil || !write {
		return err
	}
	for _, j := range dirty {
		if j.AccountID != a {
			return ErrNotFound
		}
	}
	if m.workflows == nil {
		m.workflows = map[string][]byte{}
	}
	m.workflows[a] = data
	for _, j := range dirty {
		m.jobs[jobKey(a, j.ID)] = j
	}
	return nil
}
func (p *Postgres) Workflow(ctx context.Context, a string, write, load bool, fn WorkflowChange) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	query := "SELECT snapshot FROM workflow_state WHERE account_id=$1"
	if write {
		if _, err = tx.Exec(ctx, "INSERT INTO workflow_state(account_id) VALUES($1) ON CONFLICT DO NOTHING", a); err != nil {
			return err
		}
		query += " FOR UPDATE"
	}
	var raw []byte
	if err = tx.QueryRow(ctx, query, a).Scan(&raw); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	jobs := map[string]Job{}
	if load {
		q := jobSelect + " WHERE account_id=$1 ORDER BY id"
		if write {
			q += " FOR UPDATE"
		}
		rows, e := tx.Query(ctx, q, a)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			j, e := scanJob(rows)
			if e != nil {
				return e
			}
			jobs[j.ID] = j
		}
		if e = rows.Err(); e != nil {
			return e
		}
	}
	data, dirty, err := fn(raw, jobs)
	if err != nil || !write {
		return err
	}
	for _, j := range dirty {
		if j.AccountID != a {
			return ErrNotFound
		}
		if err = saveJob(ctx, tx, j); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, "UPDATE workflow_state SET snapshot=$2 WHERE account_id=$1", a, string(data)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// TakePermit atomically consumes one human approval. Never issue another
// permit after an uncertain provider response. Reconcile proof first.
func (p *Postgres) TakePermit(ctx context.Context, a, who, id, kind, at string) (string, error) {
	var job string
	err := p.pool.QueryRow(ctx, `INSERT INTO execution_receipts(account_id,approval,job_id,worker,issued)
 SELECT q.account_id,q.dedupe_key,j.id,$2,$5 FROM queue_items q
 JOIN jobs j ON j.account_id=q.account_id AND j.id=q.job_id
 WHERE q.account_id=$1 AND q.claimed_by=$2 AND q.id=$3 AND q.kind=$4
 AND q.status='claimed' AND q.lease_until>$5 AND NOT j.stopped
 AND ((q.kind='apply.ready' AND j.status='apply_ready') OR
 (q.kind='outreach.ready' AND j.status IN ('outreach_ready','applied')))
 AND q.dedupe_key='approved:'||q.kind||':'||j.id||':'||j.updated_at
 ON CONFLICT DO NOTHING RETURNING job_id`, a, who, id, kind, at).Scan(&job)
	return job, err
}
func (m *Memory) TakePermit(_ context.Context, a, who, id, kind, at string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.queue[jobKey(a, id)]
	j := m.jobs[jobKey(a, q.JobID)]
	key := jobKey(a, q.DedupeKey)
	eligible := kind == "apply.ready" && j.Status == "apply_ready" || kind == "outreach.ready" && (j.Status == "outreach_ready" || j.Status == "applied")
	if !eligible || q.Kind != kind || q.ClaimedBy != who || q.Status != "claimed" || q.LeaseUntil <= at || j.Stopped || q.DedupeKey != "approved:"+kind+":"+j.ID+":"+j.UpdatedAt || m.permits[key] {
		return "", ErrNotFound
	}
	if m.permits == nil {
		m.permits = map[string]bool{}
	}
	m.permits[key] = true
	return j.ID, nil
}
