package store

import (
	"context"
	"encoding/json"
	"time"
)

func (j Job) PendingListing() bool {
	switch j.Status {
	case "discovered", "enriching", "shortlisted", "apply_ready", "applying", "apply_blocked":
		return true
	}
	return false
}

func Deadline(raw string) time.Time {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		if d, e := time.Parse(time.DateOnly, raw); e == nil {
			return d.Add(24 * time.Hour)
		}
	}
	return t.UTC().Truncate(time.Second)
}

// Preserve the original clock across edits. Only employer evidence overrides it.
func (j *Job) SetExpiry(at time.Time) {
	if (j.ExpirySource != "employer" && j.ExpirySource != "verified") || j.ExpiresAt == "" {
		var packet struct {
			Deadline string `json:"deadline"`
		}
		_ = json.Unmarshal(j.ApplyPacket, &packet)
		end := Deadline(packet.Deadline)
		j.ExpirySource = "employer"
		if end.IsZero() {
			start := Deadline(j.CreatedAt)
			if start.IsZero() {
				start = at.UTC()
				j.CreatedAt = start.Format(time.RFC3339)
			}
			end = start.Add(14 * 24 * time.Hour)
			j.ExpirySource = "created"
			if posted := Deadline(j.PostedAt); !posted.IsZero() && posted.Add(30*24*time.Hour).Before(end) {
				end = posted.Add(30 * 24 * time.Hour)
				j.ExpirySource = "posted"
			}
		}
		j.ExpiresAt = end.Format(time.RFC3339)
	}
	j.Refresh(at)
}

func (j *Job) Refresh(at time.Time) {
	j.Freshness = "fresh"
	if j.Status == "closed_expired" || j.Status == "expired" || j.ExpiresAt != "" && j.ExpiresAt <= at.UTC().Format(time.RFC3339) {
		j.Freshness = "stale"
	} else if j.ExpiresAt != "" && j.ExpiresAt <= at.UTC().Add(48*time.Hour).Format(time.RFC3339) {
		j.Freshness = "expiring"
	}
}
func (j Job) Unavailable(at string) bool {
	return j.Status == "closed_expired" || j.Status == "expired" || j.PendingListing() && j.ExpiresAt != "" && j.ExpiresAt <= at
}

func (m *Memory) ExpireJobs(_ context.Context, at time.Time) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	accounts := map[string]bool{}
	ts := at.UTC().Format(time.RFC3339)
	for k, j := range m.jobs {
		if !j.PendingListing() || !j.Unavailable(ts) {
			continue
		}
		m.addEventLocked(Event{AccountID: j.AccountID, JobID: j.ID, ActorRole: "system", Action: "expire", FromStatus: j.Status, ToStatus: "expired", TS: ts})
		j.Status = "expired"
		j.UpdatedAt = at.UTC().Format(time.RFC3339Nano)
		m.jobs[k] = j
		accounts[j.AccountID] = true
	}
	for key, q := range m.queue {
		status := m.jobs[jobKey(q.AccountID, q.JobID)].Status
		if (q.Status == "open" || q.Status == "claimed") && (status == "closed_expired" || status == "expired" && q.Kind != "discovery.enrich") {
			q.Status = "dead"
			m.queue[key] = q
			accounts[q.AccountID] = true
		}
	}
	return accounts, nil
}

func (p *Postgres) ExpireJobs(ctx context.Context, at time.Time) (map[string]bool, error) {
	accounts := map[string]bool{}
	// Legacy rows use the same packet and date rules as new listings.
	for {
		rows, err := p.pool.Query(ctx, jobSelect+" WHERE expires_at='' LIMIT 500")
		if err != nil {
			return nil, err
		}
		var batch []Job
		for rows.Next() {
			j, e := scanJob(rows)
			if e != nil {
				rows.Close()
				return nil, e
			}
			batch = append(batch, j)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, j := range batch {
			j.SetExpiry(at)
			if _, err = p.pool.Exec(ctx, "UPDATE jobs SET expires_at=$3,expiry_source=$4 WHERE account_id=$1 AND id=$2 AND expires_at=''", j.AccountID, j.ID, j.ExpiresAt, j.ExpirySource); err != nil {
				return nil, err
			}
			accounts[j.AccountID] = true
		}
	}
	rows, err := p.pool.Query(ctx, `WITH due AS (
 SELECT account_id,id,status FROM jobs WHERE expires_at<>'' AND expires_at<=$1 AND status IN ('discovered','enriching','shortlisted','apply_ready','applying','apply_blocked') FOR UPDATE SKIP LOCKED
 ), changed AS (
 UPDATE jobs j SET status='expired',updated_at=$2 FROM due d WHERE j.account_id=d.account_id AND j.id=d.id RETURNING j.account_id,j.id,d.status
 ), cancelled AS (
 UPDATE queue_items q SET status='dead' WHERE q.status IN ('open','claimed') AND (
 q.kind <> 'discovery.enrich' AND EXISTS (SELECT FROM changed c WHERE q.account_id=c.account_id AND q.job_id=c.id)
 OR EXISTS (SELECT FROM jobs j WHERE j.account_id=q.account_id AND j.id=q.job_id AND (j.status='closed_expired' OR (j.status='expired' AND q.kind<>'discovery.enrich'))))
 RETURNING q.account_id
 ), logged AS (
 INSERT INTO events(account_id,job_id,ts,actor_role,action,from_status,to_status)
 SELECT account_id,id,$1,'system','expire',status,'expired' FROM changed RETURNING account_id
 ) SELECT account_id FROM logged UNION SELECT account_id FROM cancelled`, at.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		if err = rows.Scan(&a); err != nil {
			return nil, err
		}
		accounts[a] = true
	}
	return accounts, rows.Err()
}
