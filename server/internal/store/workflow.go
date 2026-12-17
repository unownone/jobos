package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
)

// WorkflowChange receives only this account's jobs. Failed writes discard both
// decisions and job mutations. Never call back into the store while locked.
type BoardDelta struct {
	Definitions map[string]TagDefinition
	Create      string
	Pins        map[string]map[string]bool
}

func newDelta() *BoardDelta {
	return &BoardDelta{Definitions: map[string]TagDefinition{}, Pins: map[string]map[string]bool{}}
}

// WorkflowMutation keeps the job and its Hub history in one commit.
type WorkflowMutation struct {
	Job   Job
	Event Event
}

func (m WorkflowMutation) validFor(account string) bool {
	return m.Job.AccountID == account && m.Event.AccountID == account && m.Event.JobID == m.Job.ID && m.Event.ToStatus == m.Job.Status
}

type WorkflowChange func([]byte, map[string]Job, *BoardDelta) ([]byte, []WorkflowMutation, error)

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
	delta := newDelta()
	if load {
		for key, d := range m.tagDefs {
			if strings.HasPrefix(key, a+"\x00") {
				delta.Definitions[d.Name] = d
			}
		}
	}
	data, dirty, err := fn(m.workflows[a], jobs, delta)
	if err != nil || !write {
		return err
	}
	for _, change := range dirty {
		if !change.validFor(a) {
			return ErrNotFound
		}
	}
	if m.workflows == nil {
		m.workflows = map[string][]byte{}
	}
	if name := delta.Create; name != "" {
		m.tagDefs[jobKey(a, name)] = TagDefinition{Name: name, ValueType: "boolean", Board: &BoardRules{}}
	}
	for id, changes := range delta.Pins {
		key := jobKey(a, id)
		j := m.jobs[key]
		tags := []JobTag{}
		for _, tag := range j.Tags {
			if _, ok := changes[tag.Name]; !ok {
				tags = append(tags, tag)
			}
		}
		for name, add := range changes {
			if add {
				tags = append(tags, JobTag{Name: name, ValueType: delta.Definitions[name].ValueType})
			}
		}
		j.Tags = tags
		m.jobs[key] = j
	}
	m.workflows[a] = data
	for _, change := range dirty {
		m.jobs[jobKey(a, change.Job.ID)] = change.Job
		m.addEventLocked(change.Event)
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
	delta := newDelta()
	if load {
		sql := "SELECT name,value_type,board FROM job_tag_definitions WHERE account_id=$1 ORDER BY name"
		if write {
			sql += " FOR UPDATE"
		}
		rows, e := tx.Query(ctx, sql, a)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var d TagDefinition
			if e = rows.Scan(&d.Name, &d.ValueType, &d.Board); e != nil {
				return e
			}
			delta.Definitions[d.Name] = d
		}
		if e = rows.Err(); e != nil {
			return e
		}
	}
	data, dirty, err := fn(raw, jobs, delta)
	if err != nil || !write {
		return err
	}
	for _, change := range dirty {
		if !change.validFor(a) {
			return ErrNotFound
		}
		if err = saveJob(ctx, tx, change.Job); err != nil {
			return err
		}
		if _, err = insertEvent(ctx, tx, change.Event); err != nil {
			return err
		}
	}
	if delta.Create != "" {
		if _, err = tx.Exec(ctx, "INSERT INTO job_tag_definitions(account_id,name,value_type,board) VALUES($1,$2,'boolean','{}')", a, delta.Create); err != nil {
			return err
		}
	}
	for id, changes := range delta.Pins {
		for name, add := range changes {
			if add {
				_, err = tx.Exec(ctx, "INSERT INTO job_tags(account_id,job_id,name,value_type) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", a, id, name, delta.Definitions[name].ValueType)
			} else {
				_, err = tx.Exec(ctx, "DELETE FROM job_tags WHERE account_id=$1 AND job_id=$2 AND name=$3", a, id, name)
			}
			if err != nil {
				return err
			}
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
 AND ((q.kind='apply.ready' AND j.expires_at>$5 AND j.status='apply_ready') OR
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
	if j.Unavailable(at) || !eligible || q.Kind != kind || q.ClaimedBy != who || q.Status != "claimed" || q.LeaseUntil <= at || j.Stopped || q.DedupeKey != "approved:"+kind+":"+j.ID+":"+j.UpdatedAt || m.permits[key] {
		return "", ErrNotFound
	}
	if m.permits == nil {
		m.permits = map[string]bool{}
	}
	m.permits[key] = true
	return j.ID, nil
}
