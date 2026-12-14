package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

type TagDefinition struct {
	Board     *BoardRules `json:"board,omitempty"`
	Name      string      `json:"name"`
	ValueType string      `json:"value_type"`
}
type JobTag struct {
	Name      string `json:"name"`
	ValueType string `json:"value_type"`
	Value     any    `json:"value"`
}

func ValidateTag(t JobTag) error {
	if strings.TrimSpace(t.Name) != t.Name || t.Name == "" || len(t.Name) > 100 {
		return fmt.Errorf("tag name must be 1-100 characters without surrounding whitespace")
	}
	switch t.ValueType {
	case "int":
		if t.Value != nil {
			n, ok := t.Value.(float64)
			if !ok || math.Trunc(n) != n || n < -9007199254740991 || n > 9007199254740991 {
				return fmt.Errorf("%s requires a safe integer", t.Name)
			}
		}
	case "string":
		if t.Value != nil {
			if _, ok := t.Value.(string); !ok {
				return fmt.Errorf("%s requires a string", t.Name)
			}
		}
	case "boolean":
		if t.Value != nil {
			if _, ok := t.Value.(bool); !ok {
				return fmt.Errorf("%s requires a boolean", t.Name)
			}
		}
	default:
		return fmt.Errorf("tag type must be int, string, or boolean")
	}
	return nil
}

func (m *Memory) ListTagDefinitions(_ context.Context, account string) ([]TagDefinition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []TagDefinition
	for k, v := range m.tagDefs {
		if strings.HasPrefix(k, account+"\x00") {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (m *Memory) SaveTagDefinition(_ context.Context, account string, d TagDefinition) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobKey(account, d.Name)
	if old, ok := m.tagDefs[key]; ok && old.ValueType != d.ValueType {
		return ErrConflict
	}
	if d.Board == nil {
		d.Board = m.tagDefs[key].Board
	}
	m.tagDefs[key] = d
	return nil
}
func (m *Memory) SetJobTags(_ context.Context, account, id string, tags []JobTag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobKey(account, id)
	j, ok := m.jobs[key]
	if !ok {
		return ErrNotFound
	}
	seen := map[string]bool{}
	for _, t := range tags {
		if err := ValidateTag(t); err != nil {
			return err
		}
		if seen[t.Name] {
			return fmt.Errorf("duplicate tag: %s", t.Name)
		}
		seen[t.Name] = true
		d, ok := m.tagDefs[jobKey(account, t.Name)]
		if !ok || d.ValueType != t.ValueType {
			return fmt.Errorf("unknown tag or incorrect type: %s", t.Name)
		}
	}
	j.Tags = append([]JobTag{}, tags...)
	m.jobs[key] = j
	return nil
}

func (p *Postgres) ListTagDefinitions(ctx context.Context, account string) ([]TagDefinition, error) {
	rows, err := p.pool.Query(ctx, `SELECT name,value_type,board FROM job_tag_definitions WHERE account_id=$1 ORDER BY name`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TagDefinition
	for rows.Next() {
		var d TagDefinition
		if err = rows.Scan(&d.Name, &d.ValueType, &d.Board); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (p *Postgres) SaveTagDefinition(ctx context.Context, account string, d TagDefinition) error {
	// Simple protocol has no parameter OIDs. Encode the JSON explicitly and
	// preserve SQL NULL for ordinary tags.
	var board any
	if d.Board != nil {
		raw, err := json.Marshal(d.Board)
		if err != nil {
			return err
		}
		board = string(raw)
	}
	res, err := p.pool.Exec(ctx, `INSERT INTO job_tag_definitions(account_id,name,value_type,board) VALUES($1,$2,$3,$4::jsonb) ON CONFLICT(account_id,name) DO UPDATE SET board=COALESCE(excluded.board,job_tag_definitions.board) WHERE job_tag_definitions.value_type=excluded.value_type`, account, d.Name, d.ValueType, board)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}
func (p *Postgres) SetJobTags(ctx context.Context, account, id string, tags []JobTag) error {
	seen := map[string]bool{}
	for _, t := range tags {
		if err := ValidateTag(t); err != nil {
			return err
		}
		if seen[t.Name] {
			return fmt.Errorf("duplicate tag: %s", t.Name)
		}
		seen[t.Name] = true
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var lockedID string
	if err = tx.QueryRow(ctx, `SELECT id FROM jobs WHERE account_id=$1 AND id=$2 FOR UPDATE`, account, id).Scan(&lockedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM job_tags WHERE account_id=$1 AND job_id=$2`, account, id); err != nil {
		return err
	}
	for _, t := range tags {
		var iv, sv, bv any
		switch t.ValueType {
		case "int":
			if t.Value != nil {
				iv = int64(t.Value.(float64))
			}
		case "string":
			sv = t.Value
		case "boolean":
			bv = t.Value
		}
		res, e := tx.Exec(ctx, `INSERT INTO job_tags(account_id,job_id,name,value_type,int_value,string_value,boolean_value) SELECT $1,$2,name,value_type,$5,$6,$7 FROM job_tag_definitions WHERE account_id=$1 AND name=$3 AND value_type=$4`, account, id, t.Name, t.ValueType, iv, sv, bv)
		if e != nil {
			return e
		}
		if res.RowsAffected() == 0 {
			return fmt.Errorf("unknown tag or incorrect type: %s", t.Name)
		}
	}
	return tx.Commit(ctx)
}

func decodeTags(raw []byte) []JobTag { var tags []JobTag; _ = json.Unmarshal(raw, &tags); return tags }

func tagSortLess(a, b Job, name string, asc bool) bool {
	var av, bv any
	for _, t := range a.Tags {
		if t.Name == name {
			av = t.Value
			break
		}
	}
	for _, t := range b.Tags {
		if t.Name == name {
			bv = t.Value
			break
		}
	}
	if av == nil || bv == nil {
		if av == nil && bv == nil {
			return a.ID > b.ID
		}
		return av != nil
	}
	cmp := 0
	switch x := av.(type) {
	case float64:
		if y, ok := bv.(float64); ok {
			if x < y {
				cmp = -1
			} else if x > y {
				cmp = 1
			}
		}
	case string:
		if y, ok := bv.(string); ok {
			cmp = strings.Compare(x, y)
		}
	case bool:
		if y, ok := bv.(bool); ok {
			if !x && y {
				cmp = -1
			} else if x && !y {
				cmp = 1
			}
		}
	}
	if cmp == 0 {
		return a.ID > b.ID
	}
	if asc {
		return cmp < 0
	}
	return cmp > 0
}

// SetBoardPin changes one membership without replacing unrelated tags.
func (m *Memory) SetBoardPin(_ context.Context, account, id, name string, pinned bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.tagDefs[jobKey(account, name)]
	if d.Board == nil {
		return ErrBoardNotFound
	}
	key := jobKey(account, id)
	j, ok := m.jobs[key]
	if !ok {
		return ErrNotFound
	}
	if j.Stopped {
		return errors.New("job is paused")
	}
	tags := make([]JobTag, 0, len(j.Tags)+1)
	for _, t := range j.Tags {
		if t.Name != name {
			tags = append(tags, t)
		} else if pinned {
			return nil
		}
	}
	if pinned {
		tags = append(tags, JobTag{Name: name, ValueType: d.ValueType})
	}
	j.Tags = tags
	m.jobs[key] = j
	return nil
}

func (p *Postgres) SetBoardPin(ctx context.Context, account, id, name string, pinned bool) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var stopped bool
	err = tx.QueryRow(ctx, `SELECT stopped FROM jobs WHERE account_id=$1 AND id=$2 FOR UPDATE`, account, id).Scan(&stopped)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if stopped {
		return errors.New("job is paused")
	}
	var kind string
	err = tx.QueryRow(ctx, `SELECT value_type FROM job_tag_definitions WHERE account_id=$1 AND name=$2 AND board IS NOT NULL`, account, name).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBoardNotFound
	}
	if err != nil {
		return err
	}
	if pinned {
		_, err = tx.Exec(ctx, `INSERT INTO job_tags(account_id,job_id,name,value_type) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, account, id, name, kind)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM job_tags WHERE account_id=$1 AND job_id=$2 AND name=$3`, account, id, name)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
