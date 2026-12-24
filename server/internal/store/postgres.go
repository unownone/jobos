package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Postgres struct {
	pool *pgxpool.Pool
}

func (p *Postgres) PendingBoardSync(ctx context.Context, limit int) ([]BoardSync, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := p.pool.Query(ctx, `WITH pending AS (
 SELECT account_id FROM board_sync_outbox
 WHERE queued_at IS NOT NULL AND retry_at<=now()
 ORDER BY retry_at,queued_at,account_id LIMIT $1 FOR UPDATE SKIP LOCKED
 ), leased AS (
 UPDATE board_sync_outbox o SET retry_at=now()+interval '30 seconds'
 FROM pending WHERE o.account_id=pending.account_id RETURNING o.account_id,o.revision
 )
 SELECT l.account_id,f.uid,l.revision FROM leased l JOIN users u ON u.account_id=l.account_id
 JOIN firebase_identities f ON f.user_id=u.id WHERE coalesce(u.disabled_at,'')='' `, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []BoardSync{}
	for rows.Next() {
		var s BoardSync
		if err = rows.Scan(&s.AccountID, &s.UID, &s.Revision); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

func (p *Postgres) AckBoardSync(ctx context.Context, accountID string, revision int64) error {
	_, err := p.pool.Exec(ctx, `UPDATE board_sync_outbox SET queued_at=CASE WHEN revision=$2 THEN NULL ELSE queued_at END,
 retry_at=now() WHERE account_id=$1 AND queued_at IS NOT NULL`, accountID, revision)
	return err
}

func OpenPostgres(ctx context.Context, url string) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	// Transaction poolers (PgBouncer) reject named prepared statements (SQLSTATE 08P01).
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

func Open(ctx context.Context, databaseURL string) (Store, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return NewMemory(), nil
	}
	return OpenPostgres(ctx, databaseURL)
}

// Migrate applies schema + repair statements. Operators run this deliberately
// (`hub migrate`); the API process migrates on boot only with HUB_MIGRATE_ON_START=true.
func (p *Postgres) Migrate(ctx context.Context) error {
	return p.migrate(ctx)
}

// MigrateURL opens Postgres, applies migrations, and closes the pool.
func MigrateURL(ctx context.Context, databaseURL string) error {
	if strings.TrimSpace(databaseURL) == "" {
		return fmt.Errorf("DATABASE_URL is required for migrate")
	}
	p, err := OpenPostgres(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer p.Close()
	return p.Migrate(ctx)
}

// RequireSchema fails fast when the operator has not run `hub migrate` yet.
func (p *Postgres) RequireSchema(ctx context.Context) error {
	var name *string
	if err := p.pool.QueryRow(ctx, `SELECT to_regclass(current_schema() || '.accounts')::text`).Scan(&name); err != nil {
		return fmt.Errorf("schema check: %w", err)
	}
	if name == nil || *name == "" {
		return fmt.Errorf("database schema missing; run: hub migrate")
	}
	// Python Hub stored flag columns as INTEGER 0/1. Go writes bool; leftover
	// int4 breaks CREATE invite (pgx cannot encode false into int4).
	for _, col := range [][2]string{
		{"invites", "allow_multiple_owners"},
		{"jobs", "stopped"},
		{"people", "do_not_contact"},
		{"memory_items", "pinned"},
		{"skills", "reproducible"},
	} {
		dt, _, err := p.columnType(ctx, col[0], col[1])
		if err != nil {
			return fmt.Errorf("column type check %s.%s: %w", col[0], col[1], err)
		}
		switch dt {
		case "integer", "smallint", "bigint":
			return fmt.Errorf("column %s.%s is still %s (Python-era); run: hub migrate", col[0], col[1], dt)
		}
	}
	return nil
}

// baselineRepairSQL is the idempotent Python→Go schema repair used by
// 00001_baseline. Skill-usage columns live in 00002, not here.
func baselineRepairSQL() []string {
	return []string{
		`ALTER TABLE memory_items ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE memory_items ADD COLUMN IF NOT EXISTS job_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE memory_items ADD COLUMN IF NOT EXISTS company TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE memory_items ADD COLUMN IF NOT EXISTS pinned BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE memory_items ADD COLUMN IF NOT EXISTS tags_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE memory_items ADD COLUMN IF NOT EXISTS person_id TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS memory_items_fts ON memory_items USING GIN (to_tsvector('simple', coalesce(title,'') || ' ' || coalesce(body,'') || ' ' || coalesce(company,'')))`,
		// Python Hub used body_md; Go selects body. CREATE TABLE IF NOT EXISTS
		// does not rename columns on an existing production database.
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS body TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS account_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS slug TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'skill'`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS tags_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT 'shared'`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS owner_user_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'approved'`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS platform TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS origin TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS version INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS created_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS updated_at TEXT NOT NULL DEFAULT ''`,
		// ADD COLUMN IF NOT EXISTS is a no-op when a prior nullable column exists, so
		// older rows can still hold NULL in owner_user_id (and peers). Backfill them.
		`UPDATE skills SET owner_user_id = '' WHERE owner_user_id IS NULL`,
		`UPDATE skills SET role = '' WHERE role IS NULL`,
		`UPDATE skills SET platform = '' WHERE platform IS NULL`,
		`UPDATE skills SET body = '' WHERE body IS NULL`,
		`UPDATE skills SET origin = '' WHERE origin IS NULL`,
		`UPDATE skills SET tags_json = '[]' WHERE tags_json IS NULL`,
		copyColumnIfPresentSQL("skills", "body_md", "body"),
		// Go inserts omit Python-era NOT NULL columns; drop the constraint after copy.
		dropNotNullIfPresentSQL("skills", "body_md"),
		dropNotNullIfPresentSQL("skills", "content_hash"),
		`ALTER TABLE skill_recordings ADD COLUMN IF NOT EXISTS body TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skill_recordings ADD COLUMN IF NOT EXISTS submitter_user_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skill_recordings ADD COLUMN IF NOT EXISTS origin TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skill_recordings ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'pending'`,
		`ALTER TABLE skill_recordings ADD COLUMN IF NOT EXISTS proctor_note TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE skill_recordings ADD COLUMN IF NOT EXISTS created_at TEXT NOT NULL DEFAULT ''`,
		copyColumnIfPresentSQL("skill_recordings", "payload_json", "body"),
		copyColumnIfPresentSQL("skill_recordings", "submitted_by", "submitter_user_id"),
		dropNotNullIfPresentSQL("skill_recordings", "payload_json"),
		dropNotNullIfPresentSQL("skill_recordings", "submitted_by"),
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS capability_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS roles_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS platforms_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS install TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS auth TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS notes TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS origin TEXT NOT NULL DEFAULT 'github'`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS created_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE mcps ADD COLUMN IF NOT EXISTS updated_at TEXT NOT NULL DEFAULT ''`,
		`UPDATE mcps SET capability_json = '[]' WHERE capability_json IS NULL`,
		`UPDATE mcps SET roles_json = '[]' WHERE roles_json IS NULL`,
		`UPDATE mcps SET platforms_json = '[]' WHERE platforms_json IS NULL`,
		`UPDATE mcps SET source = '' WHERE source IS NULL`,
		`UPDATE mcps SET install = '' WHERE install IS NULL`,
		`UPDATE mcps SET auth = '' WHERE auth IS NULL`,
		`UPDATE mcps SET notes = '' WHERE notes IS NULL`,
		dropNotNullIfPresentSQL("mcps", "content_hash"),
		// Python Hub stored these as INTEGER 0/1. Go writes bool; pgx cannot encode
		// false into int4. Coerce BEFORE unique-index rebuilds so a 23505 on skills
		// cannot skip the bool repair (that left prod invites.allow_multiple_owners
		// as int4 after #50 boot-migrate aborted).
		coerceIntBoolSQL("invites", "allow_multiple_owners"),
		coerceIntBoolSQL("jobs", "stopped"),
		coerceIntBoolSQL("people", "do_not_contact"),
		coerceIntBoolSQL("memory_items", "pinned"),
		coerceIntBoolSQL("skills", "reproducible"),
		// Python PK was (account_id, id), so the same skill id can exist on many
		// accounts. Go upserts ON CONFLICT (id). Remap losers; do not delete them.
		remapDuplicateIDSQL("skills"),
		remapDuplicateIDSQL("skill_recordings"),
		`CREATE UNIQUE INDEX IF NOT EXISTS skills_id_uidx ON skills (id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS skill_recordings_id_uidx ON skill_recordings (id)`,
	}
}

// skillUsageUpSQL is the reversible "up" for skill load tracking (#63).
func skillUsageUpSQL() []string {
	return []string{
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS use_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE skills ADD COLUMN IF NOT EXISTS last_used_at TEXT NOT NULL DEFAULT ''`,
		`UPDATE skills SET use_count = 0 WHERE use_count IS NULL`,
		`UPDATE skills SET last_used_at = '' WHERE last_used_at IS NULL`,
		`CREATE TABLE IF NOT EXISTS skill_uses (
			account_id TEXT NOT NULL,
			skill_id TEXT NOT NULL,
			agent_user_id TEXT NOT NULL DEFAULT '',
			agent_label TEXT NOT NULL DEFAULT '',
			load_count INTEGER NOT NULL DEFAULT 0,
			last_used_at TEXT NOT NULL,
			PRIMARY KEY (account_id, skill_id, agent_user_id, agent_label)
		)`,
		`CREATE INDEX IF NOT EXISTS skill_uses_skill_idx ON skill_uses (skill_id)`,
		`CREATE INDEX IF NOT EXISTS skills_last_used_idx ON skills (last_used_at)`,
	}
}

// skillUsageDownSQL reverses skillUsageUpSQL (test / manual rollback only).
func skillUsageDownSQL() []string {
	return []string{
		`DROP INDEX IF EXISTS skills_last_used_idx`,
		`DROP TABLE IF EXISTS skill_uses`,
		`ALTER TABLE skills DROP COLUMN IF EXISTS last_used_at`,
		`ALTER TABLE skills DROP COLUMN IF EXISTS use_count`,
	}
}

// coerceIntBoolSQL rewrites a Python-era INTEGER flag column to BOOLEAN.
func coerceIntBoolSQL(table, column string) string {
	return fmt.Sprintf(`
DO $migrate$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = '%s'
      AND column_name = '%s'
      AND data_type IN ('integer', 'smallint', 'bigint')
  ) THEN
    EXECUTE format(
      'ALTER TABLE %%I ALTER COLUMN %%I DROP DEFAULT',
      '%s', '%s'
    );
    EXECUTE format(
      'ALTER TABLE %%I ALTER COLUMN %%I TYPE BOOLEAN USING (COALESCE(%%I, 0) <> 0)',
      '%s', '%s', '%s'
    );
    EXECUTE format(
      'ALTER TABLE %%I ALTER COLUMN %%I SET DEFAULT FALSE',
      '%s', '%s'
    );
  END IF;
END
$migrate$;`, table, column, table, column, table, column, column, table, column)
}

// copyColumnIfPresentSQL copies src into dst when src still exists (Python rename).
func copyColumnIfPresentSQL(table, src, dst string) string {
	return fmt.Sprintf(`
DO $migrate$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = '%s' AND column_name = '%s'
  ) AND EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = '%s' AND column_name = '%s'
  ) THEN
    EXECUTE format(
      'UPDATE %%I SET %%I = %%I WHERE (%%I IS NULL OR %%I::text = '''') AND %%I IS NOT NULL',
      '%s', '%s', '%s', '%s', '%s', '%s'
    );
  END IF;
END
$migrate$;`, table, src, table, dst, table, dst, src, dst, dst, src)
}

// dropNotNullIfPresentSQL lets Go inserts omit Python-era columns.
func dropNotNullIfPresentSQL(table, column string) string {
	return fmt.Sprintf(`
DO $migrate$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = '%s'
      AND column_name = '%s'
      AND is_nullable = 'NO'
  ) THEN
    EXECUTE format('ALTER TABLE %%I ALTER COLUMN %%I DROP NOT NULL', '%s', '%s');
    EXECUTE format('ALTER TABLE %%I ALTER COLUMN %%I SET DEFAULT ''''', '%s', '%s');
  END IF;
END
$migrate$;`, table, column, table, column, table, column)
}

// remapDuplicateIDSQL keeps every tenant row when Python-era (account_id, id)
// primary keys collide under Go's global id uniqueness. The winner keeps the
// bare id; losers are remapped to account_id:id (with a hash suffix on clash).
func remapDuplicateIDSQL(table string) string {
	switch table {
	case "skills":
		return `
WITH ranked AS (
  SELECT ctid AS rid, id, account_id,
         ROW_NUMBER() OVER (
           PARTITION BY id
           ORDER BY
             CASE WHEN status = 'approved' THEN 0 ELSE 1 END,
             CASE WHEN scope = 'shared' THEN 0 ELSE 1 END,
             version DESC NULLS LAST,
             updated_at DESC NULLS LAST,
             created_at DESC NULLS LAST,
             ctid ASC
         ) AS rn
  FROM skills
),
losers AS (
  SELECT rid, id AS old_id, account_id,
         account_id || ':' || id AS candidate
  FROM ranked
  WHERE rn > 1
),
planned AS (
  SELECT l.rid, l.old_id, l.account_id,
         CASE
           WHEN NOT EXISTS (SELECT 1 FROM skills s WHERE s.id = l.candidate)
             THEN l.candidate
           ELSE l.account_id || ':' || l.old_id || ':' || substr(md5(l.rid::text), 1, 12)
         END AS new_id
  FROM losers l
),
upd_rec AS (
  UPDATE skill_recordings r
  SET skill_id = p.new_id
  FROM planned p
  WHERE r.account_id = p.account_id AND r.skill_id = p.old_id
  RETURNING 1
)
UPDATE skills s
SET id = p.new_id
FROM planned p
WHERE s.ctid = p.rid;
`
	case "skill_recordings":
		return `
WITH ranked AS (
  SELECT ctid AS rid, id, account_id,
         ROW_NUMBER() OVER (
           PARTITION BY id
           ORDER BY
             CASE WHEN status = 'approved' THEN 0 WHEN status = 'pending' THEN 1 ELSE 2 END,
             created_at DESC NULLS LAST,
             ctid ASC
         ) AS rn
  FROM skill_recordings
),
losers AS (
  SELECT rid, id AS old_id, account_id,
         account_id || ':' || id AS candidate
  FROM ranked
  WHERE rn > 1
),
planned AS (
  SELECT l.rid, l.account_id,
         CASE
           WHEN NOT EXISTS (SELECT 1 FROM skill_recordings s WHERE s.id = l.candidate)
             THEN l.candidate
           ELSE l.account_id || ':' || l.old_id || ':' || substr(md5(l.rid::text), 1, 12)
         END AS new_id
  FROM losers l
)
UPDATE skill_recordings r
SET id = p.new_id
FROM planned p
WHERE r.ctid = p.rid;
`
	default:
		return fmt.Sprintf(`SELECT 1 /* unknown remap table %s */`, table)
	}
}

// RetryableOpenError is true only for transient connectivity / retryable
// Postgres classes. Permission and schema errors must fail immediately.
func RetryableOpenError(err error) bool {
	if err == nil {
		return false
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "08000", "08001", "08003", "08004", "08006", "08007", "08P01",
			"57P01", "57P02", "57P03", "53300", "40001", "40P01":
			return true
		default:
			return false
		}
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"connection refused",
		"connection reset",
		"i/o timeout",
		"tls handshake timeout",
		"no such host",
		"network is unreachable",
		"temporary failure",
		"server closed the connection",
		"unexpected eof",
		"broken pipe",
		"connect: connection timed out",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func (p *Postgres) Name() string { return "postgres" }

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

func (p *Postgres) Close() error {
	p.pool.Close()
	return nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func (p *Postgres) CreateAccount(ctx context.Context, a Account, admin User) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO accounts (id, username, password_hash, created_at) VALUES ($1,$2,$3,$4)`,
		a.ID, a.Username, a.PasswordHash, a.CreatedAt)
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	if err := insertUser(ctx, tx, admin); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) FirebaseUser(ctx context.Context, uid string) (Account, User, error) {
	u, err := scanUser(p.pool.QueryRow(ctx, userSelect+` WHERE id=(SELECT user_id FROM firebase_identities WHERE uid=$1)`, uid))
	if err != nil {
		return Account{}, User{}, err
	}
	a, err := scanAccount(p.pool.QueryRow(ctx, accountSelect+` WHERE id=$1`, u.AccountID))
	return a, u, err
}
func (p *Postgres) FirebaseLinked(ctx context.Context, userID string) (bool, error) {
	var yes bool
	err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM firebase_identities WHERE user_id=$1)`, userID).Scan(&yes)
	return yes, err
}
func (p *Postgres) FirebaseUID(ctx context.Context, userID string) (string, error) {
	var uid string
	err := p.pool.QueryRow(ctx, "SELECT uid FROM firebase_identities WHERE user_id=$1", userID).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return uid, err
}
func (p *Postgres) LinkFirebase(ctx context.Context, userID, uid, email string) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, userID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	var conflict bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id<>$1 AND lower(email)=lower($2) AND $2<>'')`, userID, email).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `INSERT INTO firebase_identities(uid,user_id,email) VALUES($1,$2,$3)`, uid, userID, email)
	if isUnique(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE users SET email=$2 WHERE id=$1`, userID, email)
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	return tx.Commit(ctx)
}
func (p *Postgres) CreateFirebaseAccount(ctx context.Context, a Account, u User, uid string, openSignup bool) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize the first account check across Hub replicas.
	if !openSignup {
		if _, err = tx.Exec(ctx, "LOCK TABLE accounts IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var exists bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM accounts)").Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrSignupClosed
		}
	}

	var conflict bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(email)=lower($1))`, u.Email).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return ErrConflict
	}
	u.PasswordHash = ""
	_, err = tx.Exec(ctx, `INSERT INTO accounts(id,username,password_hash,created_at) VALUES($1,$2,$3,$4)`, a.ID, a.Username, "", a.CreatedAt)
	if isUnique(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if err = insertUser(ctx, tx, u); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO firebase_identities(uid,user_id,email) VALUES($1,$2,$3)`, uid, u.ID, u.Email)
	if isUnique(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertUser(ctx context.Context, tx pgx.Tx, u User) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO users (id, account_id, kind, track, email, password_hash, display_name, metadata_json, created_by, disabled_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		u.ID, u.AccountID, u.Kind, u.Track, u.Email, u.PasswordHash, u.DisplayName, rawOr(u.Metadata, "{}"), u.CreatedBy, u.DisabledAt, u.CreatedAt)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func rawOr(b []byte, fallback string) string {
	if len(b) == 0 {
		return fallback
	}
	return string(b)
}

func (p *Postgres) AccountByUsername(ctx context.Context, username string) (Account, User, error) {
	a, err := scanAccount(p.pool.QueryRow(ctx, accountSelect+` WHERE lower(username)=lower($1)`, username))
	if err != nil {
		return Account{}, User{}, err
	}
	u, err := p.adminFor(ctx, a.ID)
	return a, u, err
}

func (p *Postgres) Account(ctx context.Context, id string) (Account, error) {
	return scanAccount(p.pool.QueryRow(ctx, accountSelect+` WHERE id=$1`, id))
}

func (p *Postgres) adminFor(ctx context.Context, accountID string) (User, error) {
	rows, err := p.pool.Query(ctx, userSelect+` WHERE account_id=$1 AND kind='admin' ORDER BY created_at LIMIT 1`, accountID)
	if err != nil {
		return User{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return User{}, ErrNotFound
	}
	return scanUser(rows)
}

// COALESCE keeps NULLs from older Python rows scannable into Go strings.
const accountSelect = `SELECT id, username, coalesce(password_hash,''), created_at FROM accounts`

const userSelect = `SELECT id, account_id, kind, coalesce(track,''), coalesce(email,''), coalesce(password_hash,''), coalesce(display_name,''), coalesce(metadata_json,'{}'), coalesce(created_by,''), coalesce(disabled_at,''), created_at FROM users`

func scanAccount(row pgx.Row) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return a, err
}

func scanUser(row pgx.Row) (User, error) {
	var u User
	var meta string
	err := row.Scan(&u.ID, &u.AccountID, &u.Kind, &u.Track, &u.Email, &u.PasswordHash, &u.DisplayName, &meta, &u.CreatedBy, &u.DisabledAt, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	u.Metadata = []byte(meta)
	return u, err
}

func (p *Postgres) CreateUser(ctx context.Context, u User) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO users (id, account_id, kind, track, email, password_hash, display_name, metadata_json, created_by, disabled_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		u.ID, u.AccountID, u.Kind, u.Track, u.Email, u.PasswordHash, u.DisplayName, rawOr(u.Metadata, "{}"), u.CreatedBy, u.DisabledAt, u.CreatedAt)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (p *Postgres) User(ctx context.Context, id string) (User, error) {
	return scanUser(p.pool.QueryRow(ctx, userSelect+` WHERE id=$1`, id))
}

func (p *Postgres) UserByEmail(ctx context.Context, email string) (User, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return User{}, ErrNotFound
	}
	return scanUser(p.pool.QueryRow(ctx, userSelect+` WHERE lower(email)=lower($1) AND email <> ''`, email))
}

func (p *Postgres) FirstAdmin(ctx context.Context) (User, error) {
	row := p.pool.QueryRow(ctx, userSelect+` WHERE kind='admin' AND coalesce(disabled_at,'')='' ORDER BY created_at LIMIT 1`)
	return scanUser(row)
}

func (p *Postgres) ListUsers(ctx context.Context, accountID, kind, track string) ([]User, error) {
	q := userSelect + ` WHERE account_id=$1`
	args := []any{accountID}
	if kind != "" {
		args = append(args, kind)
		q += fmt.Sprintf(" AND kind=$%d", len(args))
	}
	if track != "" {
		args = append(args, track)
		q += fmt.Sprintf(" AND track=$%d", len(args))
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveUser(ctx context.Context, u User) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE users SET kind=$2, track=$3, email=$4, password_hash=$5, display_name=$6, metadata_json=$7, disabled_at=$8
		WHERE id=$1`, u.ID, u.Kind, u.Track, u.Email, u.PasswordHash, u.DisplayName, rawOr(u.Metadata, "{}"), u.DisabledAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) CreateSession(ctx context.Context, s Session) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO sessions (id, account_id, user_id, token_hash, csrf_hash, expires_at, last_seen) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		s.ID, s.AccountID, s.UserID, s.TokenHash, s.CSRFHash, s.ExpiresAt, s.LastSeen)
	return err
}

func (p *Postgres) SessionByHash(ctx context.Context, hash string) (Session, error) {
	var s Session
	err := p.pool.QueryRow(ctx, `SELECT id, account_id, user_id, token_hash, csrf_hash, expires_at, last_seen FROM sessions WHERE token_hash=$1`, hash).
		Scan(&s.ID, &s.AccountID, &s.UserID, &s.TokenHash, &s.CSRFHash, &s.ExpiresAt, &s.LastSeen)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	return s, err
}

func (p *Postgres) SaveSession(ctx context.Context, s Session) error {
	_, err := p.pool.Exec(ctx, `UPDATE sessions SET expires_at=$2, last_seen=$3 WHERE id=$1`, s.ID, s.ExpiresAt, s.LastSeen)
	return err
}

func (p *Postgres) DeleteSession(ctx context.Context, id string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM sessions WHERE id=$1`, id)
	return err
}

func (p *Postgres) CreateAPIKey(ctx context.Context, k APIKey) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO api_keys (id, account_id, user_id, prefix, key_hash, created_at, revoked_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		k.ID, k.AccountID, k.UserID, k.Prefix, k.KeyHash, k.CreatedAt, k.RevokedAt)
	return err
}

func (p *Postgres) APIKeyByHash(ctx context.Context, hash string) (APIKey, error) {
	var k APIKey
	err := p.pool.QueryRow(ctx, `SELECT id, account_id, user_id, prefix, key_hash, created_at, revoked_at FROM api_keys WHERE key_hash=$1`, hash).
		Scan(&k.ID, &k.AccountID, &k.UserID, &k.Prefix, &k.KeyHash, &k.CreatedAt, &k.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, ErrNotFound
	}
	return k, err
}

func (p *Postgres) RevokeUserKeys(ctx context.Context, userID string, at string) error {
	_, err := p.pool.Exec(ctx, `UPDATE api_keys SET revoked_at=$2 WHERE user_id=$1 AND revoked_at=''`, userID, at)
	return err
}

func (p *Postgres) CreateInvite(ctx context.Context, inv Invite) error {
	flag, err := p.encodeBoolFlag(ctx, "invites", "allow_multiple_owners", inv.AllowMultipleOwners)
	if err != nil {
		return err
	}
	// DescribeExec: re-describe params so a post-migrate TYPE change is visible
	// even if an older statement cache still holds int4 OIDs.
	_, err = p.pool.Exec(ctx, `INSERT INTO invites (id, account_id, track, mode, secret_hash, max_redemptions, redemptions, expires_at, revoked_at, created_by, allow_multiple_owners, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		pgx.QueryExecModeDescribeExec,
		inv.ID, inv.AccountID, inv.Track, inv.Mode, inv.SecretHash, inv.MaxRedemptions, inv.Redemptions, inv.ExpiresAt, inv.RevokedAt, inv.CreatedBy, flag, inv.CreatedAt)
	return err
}

// encodeBoolFlag returns a Go value pgx can bind for a flag column that may still
// be Python-era INTEGER (0/1) or BOOLEAN. Prefer migrate (coerceIntBoolSQL); this
// keeps CreateInvite working until operators run hub migrate.
func (p *Postgres) encodeBoolFlag(ctx context.Context, table, column string, v bool) (any, error) {
	dt, _, err := p.columnType(ctx, table, column)
	if err != nil {
		return nil, err
	}
	switch dt {
	case "integer", "smallint", "bigint":
		if v {
			return 1, nil
		}
		return 0, nil
	default:
		return v, nil
	}
}

func (p *Postgres) columnType(ctx context.Context, table, column string) (dataType, udt string, err error) {
	err = p.pool.QueryRow(ctx, `SELECT data_type, udt_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name=$1 AND column_name=$2`, table, column).Scan(&dataType, &udt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return dataType, udt, err
}

func scanInvite(row pgx.Row) (Invite, error) {
	var inv Invite
	err := row.Scan(&inv.ID, &inv.AccountID, &inv.Track, &inv.Mode, &inv.SecretHash, &inv.MaxRedemptions, &inv.Redemptions, &inv.ExpiresAt, &inv.RevokedAt, &inv.CreatedBy, &inv.AllowMultipleOwners, &inv.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	return inv, err
}

// Cast through int so both Python-era INTEGER and BOOLEAN columns scan into *bool.
const inviteSelect = `SELECT id, account_id, track, mode, secret_hash, max_redemptions, redemptions, expires_at, revoked_at, created_by, (allow_multiple_owners::int <> 0), created_at FROM invites`

func (p *Postgres) Invite(ctx context.Context, id string) (Invite, error) {
	return scanInvite(p.pool.QueryRow(ctx, inviteSelect+` WHERE id=$1`, id))
}

func (p *Postgres) ListInvites(ctx context.Context, accountID string) ([]Invite, error) {
	rows, err := p.pool.Query(ctx, inviteSelect+` WHERE account_id=$1`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveInvite(ctx context.Context, inv Invite) error {
	tag, err := p.pool.Exec(ctx, `UPDATE invites SET redemptions=$2, revoked_at=$3 WHERE id=$1`, inv.ID, inv.Redemptions, inv.RevokedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) SaveJob(ctx context.Context, j Job) error { return saveJob(ctx, p.pool, j) }
func saveJob(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, j Job) error {
	j.SetExpiry(time.Now())
	_, err := db.Exec(ctx, `
		INSERT INTO jobs (
			account_id, id, company, title, location, remote, url, apply_url, apply_kind, ats, req_id,
			sources_json, status, score, owners_json, apply_packet_json, outreach_packet_json, research_json, proof_json,
			notes, description, expectations, pay, posted_at, expires_at, expiry_source, rejection_json, conflicts_json, stopped, stop_reason,
			created_at, updated_at, created_by_role
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33
		)
		ON CONFLICT (account_id, id) DO UPDATE SET
			company=EXCLUDED.company, title=EXCLUDED.title, location=EXCLUDED.location, remote=EXCLUDED.remote,
			url=EXCLUDED.url, apply_url=EXCLUDED.apply_url, apply_kind=EXCLUDED.apply_kind, ats=EXCLUDED.ats, req_id=EXCLUDED.req_id,
			sources_json=EXCLUDED.sources_json, status=EXCLUDED.status, score=EXCLUDED.score, owners_json=EXCLUDED.owners_json,
			apply_packet_json=EXCLUDED.apply_packet_json, outreach_packet_json=EXCLUDED.outreach_packet_json,
			research_json=EXCLUDED.research_json, proof_json=EXCLUDED.proof_json, notes=EXCLUDED.notes,
			description=EXCLUDED.description, expectations=EXCLUDED.expectations, pay=EXCLUDED.pay, posted_at=EXCLUDED.posted_at, expires_at=EXCLUDED.expires_at, expiry_source=EXCLUDED.expiry_source,
			rejection_json=EXCLUDED.rejection_json, conflicts_json=EXCLUDED.conflicts_json, stopped=EXCLUDED.stopped,
			stop_reason=EXCLUDED.stop_reason, updated_at=EXCLUDED.updated_at`,
		j.AccountID, j.ID, j.Company, j.Title, j.Location, j.Remote, j.URL, j.ApplyURL, j.ApplyKind, j.ATS, j.ReqID,
		rawOr(j.Sources, "[]"), j.Status, j.Score, rawOr(j.Owners, "{}"), rawOr(j.ApplyPacket, "{}"), rawOr(j.OutreachPacket, "{}"),
		rawOr(j.Research, "{}"), rawOr(j.Proof, "{}"), j.Notes, j.Description, j.Expectations, j.Pay, j.PostedAt, j.ExpiresAt, j.ExpirySource,
		rawOr(j.Rejection, "{}"), rawOr(j.Conflicts, "[]"), j.Stopped, j.StopReason, j.CreatedAt, j.UpdatedAt, j.CreatedByRole)
	return err
}

const jobSelect = `SELECT account_id, id, COALESCE(company, ''), COALESCE(title, ''), COALESCE(location, ''), COALESCE(remote, ''), COALESCE(url, ''), COALESCE(apply_url, ''), COALESCE(apply_kind, ''), COALESCE(ats, ''), COALESCE(req_id, ''),
	COALESCE(sources_json, '[]'), status, score, COALESCE(owners_json, '{}'), COALESCE(apply_packet_json, '{}'), COALESCE(outreach_packet_json, '{}'), COALESCE(research_json, '{}'), COALESCE(proof_json, '{}'),
	COALESCE(notes, ''), COALESCE(description, ''), COALESCE(expectations, ''), COALESCE(pay, ''), COALESCE(posted_at, ''), COALESCE(expires_at, ''), COALESCE(expiry_source, ''), COALESCE(rejection_json, '{}'), COALESCE(conflicts_json, '[]'), COALESCE(stopped, FALSE), COALESCE(stop_reason, ''),
	COALESCE(created_at, ''), COALESCE(updated_at, ''), COALESCE(created_by_role, ''), ` + jobTagsSelect + ` FROM jobs`

const jobCardSelect = `SELECT account_id, id, COALESCE(company, ''), COALESCE(title, ''), COALESCE(location, ''), COALESCE(remote, ''), COALESCE(url, ''), COALESCE(apply_url, ''), COALESCE(apply_kind, ''), COALESCE(ats, ''),
	status, score, COALESCE(pay, ''), COALESCE(posted_at, ''), COALESCE(expires_at, ''), COALESCE(expiry_source, ''), COALESCE(notes, ''), COALESCE(rejection_json, '{}'), COALESCE(stopped, FALSE), COALESCE(stop_reason, ''), COALESCE(updated_at, ''), ` + jobTagsSelect + ` FROM jobs`

const jobTagsSelect = `(SELECT COALESCE(json_agg(json_build_object('name', t.name, 'value_type', t.value_type, 'value', CASE t.value_type WHEN 'int' THEN to_json(t.int_value) WHEN 'string' THEN to_json(t.string_value) WHEN 'boolean' THEN to_json(t.boolean_value) END) ORDER BY t.name), '[]'::json) FROM job_tags t WHERE t.account_id=jobs.account_id AND t.job_id=jobs.id)`

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	var company, title, location, remote, jobURL, applyURL, applyKind, ats, reqID *string
	var sources, owners, apply, outreach, research, proof *string
	var notes, desc, exp, pay, posted, expires, expSrc, rejection, conflicts, stopReason, created, updated, createdBy *string
	var tags []byte
	err := row.Scan(
		&j.AccountID, &j.ID, &company, &title, &location, &remote, &jobURL, &applyURL, &applyKind, &ats, &reqID,
		&sources, &j.Status, &j.Score, &owners, &apply, &outreach, &research, &proof,
		&notes, &desc, &exp, &pay, &posted, &expires, &expSrc, &rejection, &conflicts, &j.Stopped, &stopReason,
		&created, &updated, &createdBy, &tags,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	j.Company, j.Title, j.Location, j.Remote = derefStr(company), derefStr(title), derefStr(location), derefStr(remote)
	j.URL, j.ApplyURL, j.ApplyKind, j.ATS, j.ReqID = derefStr(jobURL), derefStr(applyURL), derefStr(applyKind), derefStr(ats), derefStr(reqID)
	j.Notes, j.Description, j.Expectations, j.Pay = derefStr(notes), derefStr(desc), derefStr(exp), derefStr(pay)
	j.PostedAt, j.ExpiresAt, j.ExpirySource, j.StopReason = derefStr(posted), derefStr(expires), derefStr(expSrc), derefStr(stopReason)
	j.CreatedAt, j.UpdatedAt, j.CreatedByRole = derefStr(created), derefStr(updated), derefStr(createdBy)
	j.Refresh(time.Now())
	j.Tags = decodeTags(tags)
	j.Sources, j.Owners, j.ApplyPacket, j.OutreachPacket = []byte(derefStr(sources)), []byte(derefStr(owners)), []byte(derefStr(apply)), []byte(derefStr(outreach))
	j.Research, j.Proof, j.Rejection, j.Conflicts = []byte(derefStr(research)), []byte(derefStr(proof)), []byte(derefStr(rejection)), []byte(derefStr(conflicts))
	return j, nil
}

func scanJobCard(row pgx.Row) (Job, error) {
	var j Job
	var company, title, location, remote, jobURL, applyURL, applyKind, ats *string
	var pay, posted, expires, expSrc, notes, rejection, stopReason, updated *string
	var tags []byte
	err := row.Scan(
		&j.AccountID, &j.ID, &company, &title, &location, &remote, &jobURL, &applyURL,
		&applyKind, &ats, &j.Status, &j.Score, &pay, &posted, &expires, &expSrc,
		&notes, &rejection, &j.Stopped, &stopReason, &updated, &tags,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	j.Company, j.Title, j.Location, j.Remote = derefStr(company), derefStr(title), derefStr(location), derefStr(remote)
	j.URL, j.ApplyURL, j.ApplyKind, j.ATS = derefStr(jobURL), derefStr(applyURL), derefStr(applyKind), derefStr(ats)
	j.Pay, j.PostedAt, j.ExpiresAt, j.ExpirySource = derefStr(pay), derefStr(posted), derefStr(expires), derefStr(expSrc)
	j.Notes, j.StopReason, j.UpdatedAt = derefStr(notes), derefStr(stopReason), derefStr(updated)
	j.Refresh(time.Now())
	j.Tags = decodeTags(tags)
	j.Rejection = []byte(derefStr(rejection))
	return j, nil
}

func jobOrderSQL(f JobFilter) string {
	dir := "DESC"
	if strings.EqualFold(f.Dir, "asc") {
		dir = "ASC"
	}
	switch strings.ToLower(strings.TrimSpace(f.Sort)) {
	case "company":
		return "company " + dir + ", id DESC"
	case "title":
		return "title " + dir + ", id DESC"
	case "status":
		return "status " + dir + ", id DESC"
	case "expires_at":
		return "expires_at " + dir + ", id DESC"
	case "posted_at":
		// Empty posted_at sorts after real timestamps on DESC, which is the apply order.
		if dir == "DESC" {
			return "CASE WHEN posted_at = '' THEN 1 ELSE 0 END ASC, posted_at DESC, id DESC"
		}
		return "posted_at ASC, id DESC"
	default:
		return "updated_at " + dir + ", id DESC"
	}
}

func (p *Postgres) Job(ctx context.Context, accountID, id string) (Job, error) {
	return scanJob(p.pool.QueryRow(ctx, jobSelect+` WHERE account_id=$1 AND id=$2`, accountID, id))
}

const jobHasTag = `EXISTS (SELECT 1 FROM job_tags t WHERE t.account_id=jobs.account_id AND t.job_id=jobs.id AND t.name=$%d)`
const jobContains = `strpos(lower(concat_ws(' ',jobs.company,jobs.title,jobs.location,jobs.notes)),lower($%d))>0`

// The surrounding parentheses keep caller filters and account scope outside the union.
func boardPredicate(name string, r BoardRules, args *[]any) string {
	bind := func(predicate string, value any) string {
		*args = append(*args, value)
		return fmt.Sprintf(predicate, len(*args))
	}
	pinned := bind(jobHasTag, name)
	var auto []string
	if r.Status != "" {
		auto = append(auto, bind("jobs.status=$%d", r.Status))
	}
	if r.Stopped != nil {
		auto = append(auto, bind("jobs.stopped=$%d", *r.Stopped))
	}
	if r.Tag != "" {
		auto = append(auto, bind(jobHasTag, r.Tag))
	}
	if q := strings.TrimSpace(r.Q); q != "" {
		auto = append(auto, bind(jobContains, q))
	}
	if len(auto) == 0 {
		return pinned
	}
	return "(" + pinned + " OR (" + strings.Join(auto, " AND ") + "))"
}

func (p *Postgres) ListJobs(ctx context.Context, f JobFilter) ([]Job, int, int, error) {
	where := []string{"account_id=$1"}
	args := []any{f.AccountID}
	add := func(cond string, val any) {
		args = append(args, val)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.ExpiryAfter != "" {
		add("expires_at>$%d", f.ExpiryAfter)
	}
	if f.ExpiryUntil != "" {
		add("expires_at<=$%d", f.ExpiryUntil)
	}
	if f.Board != "" {
		// Resolve the account's definition once for both count and page. Bind only active
		// predicates so SQL does not repeatedly inspect JSON for every candidate job.
		var rules BoardRules
		err := p.pool.QueryRow(ctx, `SELECT board FROM job_tag_definitions WHERE account_id=$1 AND name=$2 AND board IS NOT NULL`, f.AccountID, f.Board).Scan(&rules)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, 0, ErrBoardNotFound
		}
		if err != nil {
			return nil, 0, 0, err
		}
		where = append(where, boardPredicate(f.Board, rules, &args))
	}
	if f.Tag != "" {
		add(jobHasTag, f.Tag)
	}
	if f.Status != "" {
		add("status=$%d", f.Status)
	}
	if f.Stopped != nil {
		add("stopped=$%d", *f.Stopped)
	}
	if f.ApplyKind != "" {
		add("apply_kind=$%d", f.ApplyKind)
	}
	if f.ApplyURL != "" {
		add("apply_url=$%d", f.ApplyURL)
	}
	if len(f.IDs) > 0 {
		add("id = ANY($%d)", f.IDs)
	}
	if f.Location != "" {
		add("location ILIKE $%d", "%"+f.Location+"%")
	}
	if f.Company != "" {
		add("company ILIKE $%d", "%"+f.Company+"%")
	}
	if f.Remote != "" {
		add("lower(remote)=lower($%d)", f.Remote)
	}
	if f.HasPay != nil {
		if *f.HasPay {
			where = append(where, "pay <> ''")
		} else {
			where = append(where, "pay = ''")
		}
	}
	if f.ScoreMin != nil {
		add("score >= $%d", *f.ScoreMin)
	}
	if f.ScoreMax != nil {
		add("score <= $%d", *f.ScoreMax)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		add(jobContains, q)
	}
	if len(f.Lane) > 0 {
		args = append(args, f.Lane)
		where = append(where, fmt.Sprintf("status = ANY($%d)", len(args)))
	}
	clause := strings.Join(where, " AND ")
	var matched int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE `+clause, args...).Scan(&matched); err != nil {
		return nil, 0, 0, err
	}
	card := strings.EqualFold(f.View, "card")
	selectSQL := jobSelect
	if card {
		selectSQL = jobCardSelect
	}
	qArgs := append([]any{}, args...)
	order := jobOrderSQL(f)
	if f.SortTag != "" {
		qArgs = append(qArgs, f.SortTag)
		n := len(qArgs)
		dir := "DESC"
		if strings.EqualFold(f.Dir, "asc") {
			dir = "ASC"
		}
		// The definition guarantees a consistent type; missing and valueless tags sort last.
		order = fmt.Sprintf(`(SELECT t.int_value FROM job_tags t WHERE t.account_id=jobs.account_id AND t.job_id=jobs.id AND t.name=$%d) %s NULLS LAST, (SELECT t.string_value FROM job_tags t WHERE t.account_id=jobs.account_id AND t.job_id=jobs.id AND t.name=$%d) %s NULLS LAST, (SELECT t.boolean_value FROM job_tags t WHERE t.account_id=jobs.account_id AND t.job_id=jobs.id AND t.name=$%d) %s NULLS LAST, id DESC`, n, dir, n, dir, n, dir)
	}
	q := selectSQL + ` WHERE ` + clause + ` ORDER BY ` + order
	if f.Limit > 0 {
		qArgs = append(qArgs, f.Limit)
		q += fmt.Sprintf(" LIMIT $%d", len(qArgs))
	}
	if f.Offset > 0 {
		qArgs = append(qArgs, f.Offset)
		q += fmt.Sprintf(" OFFSET $%d", len(qArgs))
	}
	rows, err := p.pool.Query(ctx, q, qArgs...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		if card {
			j, err = scanJobCard(rows)
		} else {
			j, err = scanJob(rows)
		}
		if err != nil {
			return nil, 0, 0, err
		}
		out = append(out, j)
	}
	return out, matched, matched, rows.Err()
}

func (p *Postgres) DeleteJob(ctx context.Context, accountID, id string) error {
	tag, err := p.pool.Exec(ctx, `
 WITH removed AS (DELETE FROM jobs WHERE account_id=$1 AND id=$2 RETURNING account_id,id),
 unlinked AS (
 UPDATE people p SET
 job_id=CASE WHEN p.job_id=r.id THEN COALESCE(p.other_job_ids[1],'') ELSE p.job_id END,
 other_job_ids=CASE WHEN p.job_id=r.id THEN p.other_job_ids[2:] ELSE array_remove(p.other_job_ids,r.id) END
 FROM removed r WHERE p.account_id=r.account_id AND (p.job_id=r.id OR r.id=ANY(p.other_job_ids))
 )
 SELECT id FROM removed`, accountID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) FindDuplicate(ctx context.Context, accountID, applyURL, company, title, location string, req ...string) (Job, bool, error) {
	if len(req) > 0 && req[0] != "" {
		row, e := scanJob(p.pool.QueryRow(ctx, jobSelect+` WHERE account_id=$1 AND
 ((lower(company)=lower($2) AND req_id=$3) OR (COALESCE(req_id,'')='' AND
 (($4<>'' AND (btrim(apply_url)=$4 OR (btrim(apply_url)='' AND btrim(url)=$4))) OR
 (lower(company)=lower($2) AND lower(title)=lower($5) AND lower(location)=lower($6) AND ($4='' OR btrim(apply_url)='')))))
 ORDER BY (req_id=$3) DESC NULLS LAST LIMIT 1`, accountID, company, req[0], strings.TrimSpace(applyURL), title, location))
		if errors.Is(e, ErrNotFound) {
			return Job{}, false, nil
		}
		return row, e == nil, e
	}
	applyURL = strings.TrimSpace(applyURL)
	if applyURL != "" {
		j, err := scanJob(p.pool.QueryRow(ctx, jobSelect+` WHERE account_id=$1 AND btrim(apply_url)=$2 LIMIT 1`, accountID, applyURL))
		if err == nil {
			return j, true, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Job{}, false, err
		}
		// A listing URL matches only when that row has no apply URL.
		j, err = scanJob(p.pool.QueryRow(ctx, jobSelect+` WHERE account_id=$1 AND btrim(apply_url)='' AND btrim(url)=$2 LIMIT 1`, accountID, applyURL))
		if err == nil {
			return j, true, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Job{}, false, err
		}
	}
	// Name fallback only when the incoming apply URL is empty or the stored apply URL is empty.
	j, err := scanJob(p.pool.QueryRow(ctx, jobSelect+` WHERE account_id=$1 AND lower(company)=lower($2) AND lower(title)=lower($3) AND lower(location)=lower($4) AND ($5 = '' OR btrim(apply_url) = '') LIMIT 1`,
		accountID, company, title, location, applyURL))
	if errors.Is(err, ErrNotFound) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	return j, true, nil
}

func (p *Postgres) CountByStatus(ctx context.Context, accountID string) (map[string]int, error) {
	counts, err := p.AccountCounts(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return counts.JobsByStatus, nil
}

func (p *Postgres) AccountCounts(ctx context.Context, accountID string) (AccountCounts, error) {
	out := AccountCounts{JobsByStatus: map[string]int{}}
	rows, err := p.pool.Query(ctx, `SELECT status, stopped, count(*) FROM jobs WHERE account_id=$1 GROUP BY status, stopped`, accountID)
	if err != nil {
		return AccountCounts{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var stopped bool
		var n int
		if err := rows.Scan(&status, &stopped, &n); err != nil {
			return AccountCounts{}, err
		}
		out.JobsTotal += n
		out.JobsByStatus[status] += n
		if stopped {
			out.JobsStopped += n
		}
	}
	if err := rows.Err(); err != nil {
		return AccountCounts{}, err
	}
	qrows, err := p.pool.Query(ctx, `SELECT status, count(*) FROM queue_items WHERE account_id=$1 AND status IN ('open','claimed') GROUP BY status`, accountID)
	if err != nil {
		return AccountCounts{}, err
	}
	defer qrows.Close()
	for qrows.Next() {
		var status string
		var n int
		if err := qrows.Scan(&status, &n); err != nil {
			return AccountCounts{}, err
		}
		switch status {
		case "open":
			out.QueueOpen = n
		case "claimed":
			out.QueueClaimed = n
		}
	}
	if err := qrows.Err(); err != nil {
		return AccountCounts{}, err
	}
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM skills WHERE account_id=$1 OR (scope='shared' AND status='approved' AND (account_id='shared' OR coalesce(account_id,'')=''))`, accountID).Scan(&out.Skills); err != nil {
		return AccountCounts{}, err
	}
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM mcps WHERE account_id=$1 OR account_id='shared'`, accountID).Scan(&out.MCPs); err != nil {
		return AccountCounts{}, err
	}
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM memory_items WHERE account_id=$1`, accountID).Scan(&out.Memory); err != nil {
		return AccountCounts{}, err
	}
	return out, nil
}

func (p *Postgres) AddEvent(ctx context.Context, e Event) (Event, error) {
	return insertEvent(ctx, p.pool, e)
}

func insertEvent(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, e Event) (Event, error) {
	err := db.QueryRow(ctx, `
		INSERT INTO events (account_id, ts, job_id, actor_role, actor, action, from_status, to_status, note, fields_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		e.AccountID, e.TS, e.JobID, e.ActorRole, e.Actor, e.Action, e.FromStatus, e.ToStatus, e.Note, rawOr(e.Fields, "{}")).Scan(&e.ID)
	return e, err
}

func (p *Postgres) ListEvents(ctx context.Context, accountID, jobID string, limit int) ([]Event, error) {
	return p.events(ctx, accountID, jobID, limit, false, "", "")
}

func (p *Postgres) FocusEvents(ctx context.Context, accountID, jobID string) ([]Event, error) {
	return p.events(ctx, accountID, jobID, 0, true, "", "")
}

func (p *Postgres) ControllerEvents(ctx context.Context, accountID, grantID, since string) ([]Event, error) {
	return p.events(ctx, accountID, "", 100, false, "controller."+grantID, since)
}
func (p *Postgres) events(ctx context.Context, accountID, jobID string, limit int, focus bool, action, since string) ([]Event, error) {
	fields := "fields_json"
	if focus { // Keep large job patches and application packets out of the overview.
		fields = `CASE WHEN action LIKE 'focus.%' THEN fields_json::text WHEN action IN ('patch','create') THEN json_build_object('status',fields_json::jsonb->>'status','controller_id',fields_json::jsonb->>'controller_id')::text ELSE '{}' END`
	}
	q := `SELECT id, account_id, ts, COALESCE(job_id, ''), COALESCE(actor_role, ''), COALESCE(actor, ''), action, COALESCE(from_status, ''), COALESCE(to_status, ''), COALESCE(note, ''), COALESCE((` + fields + `), '{}') FROM events WHERE account_id=$1`
	if focus {
		q += " AND (action LIKE 'focus.%' OR action IN ('create','patch') OR to_status <> '')"
	}
	args := []any{accountID}
	if jobID != "" {
		args = append(args, jobID)
		if focus {
			q += " AND (job_id=$2 OR action='focus.timing')"
		} else {
			q += " AND job_id=$2"
		}
	}
	if action != "" {
		args = append(args, action)
		q += fmt.Sprintf(" AND action=$%d", len(args))
	}
	if action != "" {
		// Keep the newest audit entries plus every live worker report even on busy grants.
		q = "(" + q + " ORDER BY id DESC LIMIT 100) UNION (" + q + " AND note='report_worker' AND ts >= $3) ORDER BY id DESC"
		args = append(args, since)
	} else {
		q += " ORDER BY id DESC"
	}
	if !focus && action == "" {
		if limit <= 0 {
			limit = 100
		}
		args = append(args, limit)
		q += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func scanEvent(row pgx.Row) (Event, error) {
	var e Event
	var jobID, actorRole, actor, fromStatus, toStatus, note, fields *string
	if err := row.Scan(&e.ID, &e.AccountID, &e.TS, &jobID, &actorRole, &actor, &e.Action, &fromStatus, &toStatus, &note, &fields); err != nil {
		return Event{}, err
	}
	e.JobID = derefStr(jobID)
	e.ActorRole = derefStr(actorRole)
	e.Actor = derefStr(actor)
	e.FromStatus = derefStr(fromStatus)
	e.ToStatus = derefStr(toStatus)
	e.Note = derefStr(note)
	e.Fields = []byte(derefStr(fields))
	return e, nil
}

func (p *Postgres) SaveQueue(ctx context.Context, q QueueItem) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO queue_items (id, account_id, kind, track, job_id, payload_json, status, claimed_by, lease_until, attempts, dedupe_key, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO UPDATE SET status=EXCLUDED.status, claimed_by=EXCLUDED.claimed_by, lease_until=EXCLUDED.lease_until, attempts=EXCLUDED.attempts, payload_json=EXCLUDED.payload_json`,
		q.ID, q.AccountID, q.Kind, q.Track, q.JobID, rawOr(q.Payload, "{}"), q.Status, q.ClaimedBy, q.LeaseUntil, q.Attempts, q.DedupeKey, q.CreatedAt)
	return err
}

const queueSelect = `SELECT id, account_id, kind, track, job_id, payload_json, status, claimed_by, lease_until, attempts, dedupe_key, created_at FROM queue_items`

func scanQueue(row pgx.Row) (QueueItem, error) {
	var q QueueItem
	var payload string
	err := row.Scan(&q.ID, &q.AccountID, &q.Kind, &q.Track, &q.JobID, &payload, &q.Status, &q.ClaimedBy, &q.LeaseUntil, &q.Attempts, &q.DedupeKey, &q.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueueItem{}, ErrNotFound
	}
	q.Payload = []byte(payload)
	return q, err
}

func (p *Postgres) QueueByID(ctx context.Context, accountID, id string) (QueueItem, error) {
	return scanQueue(p.pool.QueryRow(ctx, queueSelect+` WHERE account_id=$1 AND id=$2`, accountID, id))
}

func (p *Postgres) QueueByDedupe(ctx context.Context, accountID, key string) (QueueItem, bool, error) {
	q, err := scanQueue(p.pool.QueryRow(ctx, queueSelect+` WHERE account_id=$1 AND dedupe_key=$2`, accountID, key))
	if errors.Is(err, ErrNotFound) {
		return QueueItem{}, false, nil
	}
	if err != nil {
		return QueueItem{}, false, err
	}
	return q, true, nil
}

func (p *Postgres) ClaimQueue(ctx context.Context, accountID, who string, kinds []string, now, leaseUntil string) (QueueItem, bool, error) {
	row := p.pool.QueryRow(ctx, `
		WITH picked AS (
			SELECT id FROM queue_items
			 WHERE account_id=$1
			   AND kind = ANY($2)
 AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.account_id=$1 AND j.id=queue_items.job_id AND (j.status='closed_expired' OR (queue_items.kind<>'discovery.enrich' AND (j.status='expired' OR (j.status IN ('discovered','enriching','shortlisted','apply_ready','applying','apply_blocked') AND j.expires_at<=$3)))))
 AND NOT EXISTS (SELECT 1 FROM execution_receipts e WHERE e.account_id=$1 AND e.approval=queue_items.dedupe_key)
 AND (kind NOT IN ('apply.ready','outreach.ready','apply.blocked_retry') OR EXISTS
 (SELECT 1 FROM jobs j WHERE j.account_id=$1 AND j.id=queue_items.job_id AND NOT j.stopped
 AND queue_items.dedupe_key='approved:'||queue_items.kind||':'||j.id||':'||j.updated_at))
			   AND status IN ('open','claimed')
			   AND (status='open' OR lease_until='' OR lease_until < $3)
			 ORDER BY id
			 LIMIT 1
			 FOR UPDATE SKIP LOCKED
		)
		UPDATE queue_items q
		   SET status='claimed', claimed_by=$4, lease_until=$5
		  FROM picked
		 WHERE q.id = picked.id
		RETURNING q.id, q.account_id, q.kind, q.track, q.job_id, q.payload_json, q.status, q.claimed_by, q.lease_until, q.attempts, q.dedupe_key, q.created_at`,
		accountID, kinds, now, who, leaseUntil)
	q, err := scanQueue(row)
	if errors.Is(err, ErrNotFound) {
		return QueueItem{}, false, nil
	}
	if err != nil {
		return QueueItem{}, false, err
	}
	return q, true, nil
}

func (p *Postgres) ListQueueForJobs(ctx context.Context, accountID string, jobIDs []string) ([]QueueItem, error) {
	if len(jobIDs) == 0 {
		return []QueueItem{}, nil
	}
	rows, err := p.pool.Query(ctx, queueSelect+` WHERE account_id=$1 AND status='claimed' AND job_id = ANY($2)`, accountID, jobIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QueueItem
	for rows.Next() {
		item, err := scanQueue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if out == nil {
		out = []QueueItem{}
	}
	return out, rows.Err()
}

func (p *Postgres) ListQueue(ctx context.Context, accountID, claimedBy, status string) ([]QueueItem, error) {
	q := queueSelect + ` WHERE account_id=$1`
	args := []any{accountID}
	if claimedBy != "" {
		args = append(args, claimedBy)
		q += fmt.Sprintf(" AND claimed_by=$%d", len(args))
	}
	if status != "" {
		args = append(args, status)
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QueueItem
	for rows.Next() {
		item, err := scanQueue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (p *Postgres) SavePerson(ctx context.Context, person Person) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO people (account_id, id, name, title, company, job_id, linkedin_url, email, email_confidence, do_not_contact, touches_json, notes, created_at, updated_at,other_job_ids)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,COALESCE($15,'{}'::text[]))
		ON CONFLICT (account_id, id) DO UPDATE SET
			other_job_ids=excluded.other_job_ids,name=EXCLUDED.name, title=EXCLUDED.title, company=EXCLUDED.company, job_id=EXCLUDED.job_id,
			linkedin_url=EXCLUDED.linkedin_url, email=EXCLUDED.email, email_confidence=EXCLUDED.email_confidence,
			do_not_contact=EXCLUDED.do_not_contact, touches_json=EXCLUDED.touches_json, notes=EXCLUDED.notes, updated_at=EXCLUDED.updated_at`,
		person.AccountID, person.ID, person.Name, person.Title, person.Company, person.JobID, person.LinkedinURL, person.Email,
		person.EmailConfidence, person.DoNotContact, rawOr(person.Touches, "[]"), person.Notes, person.CreatedAt, person.UpdatedAt, person.OtherJobIDs)
	return err
}

func (p *Postgres) Person(ctx context.Context, accountID, id string) (Person, error) {
	return scanPerson(p.pool.QueryRow(ctx, personSelect+` WHERE account_id=$1 AND id=$2`, accountID, id))
}

const personSelect = `SELECT account_id, id, name, title, company, job_id, linkedin_url, email, email_confidence, do_not_contact, touches_json, notes, created_at, updated_at,other_job_ids FROM people`

func scanPerson(row pgx.Row) (Person, error) {
	var person Person
	var touches string
	err := row.Scan(&person.AccountID, &person.ID, &person.Name, &person.Title, &person.Company, &person.JobID, &person.LinkedinURL, &person.Email, &person.EmailConfidence, &person.DoNotContact, &touches, &person.Notes, &person.CreatedAt, &person.UpdatedAt, &person.OtherJobIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrNotFound
	}
	person.Touches = []byte(touches)
	return person, err
}

func (p *Postgres) ListPeople(ctx context.Context, accountID, company, jobID string) ([]Person, error) {
	q := personSelect + ` WHERE account_id=$1`
	args := []any{accountID}
	if company != "" {
		args = append(args, company)
		q += fmt.Sprintf(" AND lower(company)=lower($%d)", len(args))
	}
	if jobID != "" {
		args = append(args, jobID)
		q += fmt.Sprintf(" AND (job_id=$%[1]d OR $%[1]d=ANY(other_job_ids))", len(args))
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		person, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, person)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveMemory(ctx context.Context, item MemoryItem) error {
	tags := item.Tags
	if len(tags) == 0 {
		tags = []byte("[]")
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO memory_items (id, account_id, pod, kind, title, body, job_id, company, person_id, content_hash, importance, expires_at, pinned, tags_json, solidify_status, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		ON CONFLICT (id) DO UPDATE SET
			pod=EXCLUDED.pod, kind=EXCLUDED.kind, title=EXCLUDED.title, body=EXCLUDED.body, job_id=EXCLUDED.job_id,
			company=EXCLUDED.company, person_id=EXCLUDED.person_id, content_hash=EXCLUDED.content_hash, importance=EXCLUDED.importance,
			expires_at=EXCLUDED.expires_at, pinned=EXCLUDED.pinned, tags_json=EXCLUDED.tags_json,
			solidify_status=EXCLUDED.solidify_status, updated_at=EXCLUDED.updated_at`,
		item.ID, item.AccountID, item.Pod, item.Kind, item.Title, item.Body, item.JobID, item.Company, item.PersonID, item.ContentHash, item.Importance, item.ExpiresAt, item.Pinned, string(tags), item.SolidifyStatus, item.CreatedBy, item.CreatedAt, item.UpdatedAt)
	return err
}

func scanMemory(row pgx.Row) (MemoryItem, error) {
	var item MemoryItem
	var tags string
	err := row.Scan(&item.ID, &item.AccountID, &item.Pod, &item.Kind, &item.Title, &item.Body, &item.JobID, &item.Company, &item.PersonID, &item.ContentHash, &item.Importance, &item.ExpiresAt, &item.Pinned, &tags, &item.SolidifyStatus, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MemoryItem{}, ErrNotFound
	}
	if tags != "" {
		item.Tags = []byte(tags)
	}
	return item, err
}

const memorySelect = `SELECT id, account_id, pod, kind, title, body, job_id, company, person_id, content_hash, importance, expires_at, pinned, tags_json, solidify_status, created_by, created_at, updated_at FROM memory_items`

func (p *Postgres) Memory(ctx context.Context, accountID, id string) (MemoryItem, error) {
	return scanMemory(p.pool.QueryRow(ctx, memorySelect+` WHERE account_id=$1 AND id=$2`, accountID, id))
}

func (p *Postgres) ListMemory(ctx context.Context, accountID, pod string) ([]MemoryItem, error) {
	q := memorySelect + ` WHERE account_id=$1`
	args := []any{accountID}
	if pod != "" {
		args = append(args, pod, pod+":%")
		q += fmt.Sprintf(" AND (pod=$%d OR pod LIKE $%d)", len(args)-1, len(args))
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryItem
	for rows.Next() {
		item, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (p *Postgres) DeleteMemory(ctx context.Context, accountID, id string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM memory_items WHERE account_id=$1 AND id=$2`, accountID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) SaveMessage(ctx context.Context, msg Message) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO messages (id, account_id, from_user_id, to_user_id, to_track, job_id, type, body, created_at, read_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET read_at=EXCLUDED.read_at`,
		msg.ID, msg.AccountID, msg.FromUserID, msg.ToUserID, msg.ToTrack, msg.JobID, msg.Type, msg.Body, msg.CreatedAt, msg.ReadAt)
	return err
}

func scanMessage(row pgx.Row) (Message, error) {
	var msg Message
	err := row.Scan(&msg.ID, &msg.AccountID, &msg.FromUserID, &msg.ToUserID, &msg.ToTrack, &msg.JobID, &msg.Type, &msg.Body, &msg.CreatedAt, &msg.ReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	return msg, err
}

func (p *Postgres) ListMessages(ctx context.Context, accountID string, unreadOnly bool) ([]Message, error) {
	q := `SELECT id, account_id, from_user_id, to_user_id, to_track, job_id, type, body, created_at, read_at FROM messages WHERE account_id=$1`
	if unreadOnly {
		q += ` AND read_at=''`
	}
	q += ` ORDER BY created_at DESC`
	rows, err := p.pool.Query(ctx, q, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		msg, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

func (p *Postgres) Message(ctx context.Context, accountID, id string) (Message, error) {
	return scanMessage(p.pool.QueryRow(ctx, `SELECT id, account_id, from_user_id, to_user_id, to_track, job_id, type, body, created_at, read_at FROM messages WHERE account_id=$1 AND id=$2`, accountID, id))
}

func (p *Postgres) SaveSkill(ctx context.Context, s Skill) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO skills (id, account_id, slug, name, kind, role, tags_json, scope, owner_user_id, status, platform, body, origin, version, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, body=EXCLUDED.body, status=EXCLUDED.status, tags_json=EXCLUDED.tags_json, scope=EXCLUDED.scope, version=EXCLUDED.version, updated_at=EXCLUDED.updated_at`,
		s.ID, s.AccountID, s.Slug, s.Name, s.Kind, s.Role, rawOr(s.Tags, "[]"), s.Scope, s.OwnerID, s.Status, s.Platform, s.Body, s.Origin, s.Version, s.CreatedAt, s.UpdatedAt)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

// nullText scans nullable TEXT into Go strings. Python-era rows and ADD COLUMN
// IF NOT EXISTS drift leave NULLs that plain string Scan rejects.
func nullText(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

func scanSkill(row pgx.Row) (Skill, error) {
	var s Skill
	var accountID, slug, name, kind, role, tags, scope, owner, status, platform, body, origin, lastUsed, createdAt, updatedAt *string
	var version, useCount *int
	err := row.Scan(&s.ID, &accountID, &slug, &name, &kind, &role, &tags, &scope, &owner, &status, &platform, &body, &origin, &version, &useCount, &lastUsed, &createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Skill{}, ErrNotFound
	}
	if err != nil {
		return Skill{}, err
	}
	s.AccountID = nullText(accountID, "")
	s.Slug = nullText(slug, "")
	s.Name = nullText(name, "")
	s.Kind = nullText(kind, "skill")
	s.Role = nullText(role, "")
	s.Tags = []byte(nullText(tags, "[]"))
	s.Scope = nullText(scope, "shared")
	s.OwnerID = nullText(owner, "")
	s.Status = nullText(status, "approved")
	s.Platform = nullText(platform, "")
	s.Body = nullText(body, "")
	s.Origin = nullText(origin, "")
	if version != nil {
		s.Version = *version
	} else {
		s.Version = 1
	}
	if useCount != nil {
		s.UseCount = *useCount
	}
	s.LastUsedAt = nullText(lastUsed, "")
	s.CreatedAt = nullText(createdAt, "")
	s.UpdatedAt = nullText(updatedAt, "")
	return s, nil
}

// COALESCE keeps NULLs from older Python / schema-drift rows scannable.
const skillSelect = `SELECT id, coalesce(account_id,''), coalesce(slug,''), coalesce(name,''), coalesce(kind,'skill'), coalesce(role,''), coalesce(tags_json,'[]'), coalesce(scope,'shared'), coalesce(owner_user_id,''), coalesce(status,'approved'), coalesce(platform,''), coalesce(body,''), coalesce(origin,''), coalesce(version,1), coalesce(use_count,0), coalesce(last_used_at,''), coalesce(created_at,''), coalesce(updated_at,'') FROM skills`

func (p *Postgres) Skill(ctx context.Context, id string) (Skill, error) {
	return scanSkill(p.pool.QueryRow(ctx, skillSelect+` WHERE id=$1`, id))
}

func (p *Postgres) ListSkills(ctx context.Context, accountID, scope, status, tag string) ([]Skill, error) {
	rows, _, err := p.ListSkillsFiltered(ctx, SkillFilter{AccountID: accountID, Scope: scope, Status: status, Tag: tag})
	return rows, err
}

func (p *Postgres) ListSkillsFiltered(ctx context.Context, f SkillFilter) ([]Skill, int, error) {
	// Match store.SkillVisibleToAccount: own rows, plus approved starter catalog.
	q := skillSelect + ` WHERE (account_id=$1 OR (scope='shared' AND status='approved' AND (account_id='shared' OR coalesce(account_id,'')='')))`
	args := []any{f.AccountID}
	if f.Scope != "" {
		args = append(args, f.Scope)
		q += fmt.Sprintf(" AND scope=$%d", len(args))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if !f.ViewerAdmin && f.ViewerUserID != "" {
		args = append(args, f.ViewerUserID)
		q += fmt.Sprintf(" AND ((scope='shared' AND status='approved') OR (scope='local' AND owner_user_id=$%d))", len(args))
	}
	if f.Tag != "" {
		args = append(args, "%\""+f.Tag+"\"%")
		q += fmt.Sprintf(" AND tags_json LIKE $%d", len(args))
	}
	if f.Query != "" {
		args = append(args, "%"+strings.ToLower(f.Query)+"%")
		q += fmt.Sprintf(" AND (lower(name) LIKE $%d OR lower(slug) LIKE $%d)", len(args), len(args))
	}
	switch strings.ToLower(strings.TrimSpace(f.Used)) {
	case "used":
		q += ` AND coalesce(use_count,0) > 0`
	case "unused":
		q += ` AND coalesce(use_count,0) = 0`
	}
	countQ := "SELECT count(*) FROM (" + q + ") AS filtered"
	var total int
	if err := p.pool.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	switch f.Sort {
	case "updated":
		q += ` ORDER BY updated_at DESC, name ASC`
	case "last_used":
		q += ` ORDER BY last_used_at DESC NULLS LAST, name ASC`
	case "use_count":
		q += ` ORDER BY use_count DESC, name ASC`
	default:
		q += ` ORDER BY name ASC`
	}
	if f.Limit > 0 {
		args = append(args, f.Limit)
		q += fmt.Sprintf(" LIMIT $%d", len(args))
		if f.Offset > 0 {
			args = append(args, f.Offset)
			q += fmt.Sprintf(" OFFSET $%d", len(args))
		}
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Skill
	for rows.Next() {
		s, err := scanSkill(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

func (p *Postgres) RecordSkillUse(ctx context.Context, accountID, skillID, agentUserID, agentLabel, at string) error {
	if skillID == "" {
		return nil
	}
	if at == "" {
		at = time.Now().UTC().Format(time.RFC3339)
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO skill_uses (account_id, skill_id, agent_user_id, agent_label, load_count, last_used_at)
		VALUES ($1,$2,$3,$4,1,$5)
		ON CONFLICT (account_id, skill_id, agent_user_id, agent_label) DO UPDATE SET
			load_count = skill_uses.load_count + 1,
			last_used_at = EXCLUDED.last_used_at`,
		accountID, skillID, agentUserID, agentLabel, at)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE skills SET use_count = coalesce(use_count,0) + 1, last_used_at = $2
		WHERE id = $1 AND (account_id = $3 OR account_id = 'shared' OR coalesce(account_id,'') = '')`, skillID, at, accountID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListSkillUses(ctx context.Context, accountID, skillID string) ([]SkillUse, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT coalesce(account_id,''), coalesce(skill_id,''), coalesce(agent_user_id,''), coalesce(agent_label,''),
		       coalesce(load_count,0), coalesce(last_used_at,'')
		FROM skill_uses
		WHERE skill_id=$1 AND account_id=$2 AND $2 <> ''
		ORDER BY load_count DESC, last_used_at DESC`, skillID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SkillUse
	for rows.Next() {
		var u SkillUse
		if err := rows.Scan(&u.AccountID, &u.SkillID, &u.AgentUserID, &u.AgentLabel, &u.LoadCount, &u.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if out == nil {
		out = []SkillUse{}
	}
	return out, rows.Err()
}

func (p *Postgres) SaveMCP(ctx context.Context, item MCP) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO mcps (account_id, id, slug, name, kind, status, capability_json, roles_json, platforms_json, source, install, auth, notes, origin, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (account_id, id) DO UPDATE SET
			name=EXCLUDED.name, kind=EXCLUDED.kind, status=EXCLUDED.status, capability_json=EXCLUDED.capability_json,
			roles_json=EXCLUDED.roles_json, platforms_json=EXCLUDED.platforms_json, source=EXCLUDED.source,
			install=EXCLUDED.install, auth=EXCLUDED.auth, notes=EXCLUDED.notes, updated_at=EXCLUDED.updated_at`,
		item.AccountID, item.ID, item.Slug, item.Name, item.Kind, item.Status, rawOr(item.Capability, "[]"), rawOr(item.Roles, "[]"),
		rawOr(item.Platforms, "[]"), item.Source, item.Install, item.Auth, item.Notes, item.Origin, item.CreatedAt, item.UpdatedAt)
	return err
}

func scanMCP(row pgx.Row) (MCP, error) {
	var item MCP
	var accountID, id, slug, name, kind, status, capability, roles, platforms, source, install, auth, notes, origin, createdAt, updatedAt *string
	err := row.Scan(&accountID, &id, &slug, &name, &kind, &status, &capability, &roles, &platforms, &source, &install, &auth, &notes, &origin, &createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MCP{}, ErrNotFound
	}
	if err != nil {
		return MCP{}, err
	}
	item.AccountID = nullText(accountID, "")
	item.ID = nullText(id, "")
	item.Slug = nullText(slug, "")
	item.Name = nullText(name, "")
	item.Kind = nullText(kind, "mcp")
	item.Status = nullText(status, "adopted")
	item.Capability = []byte(nullText(capability, "[]"))
	item.Roles = []byte(nullText(roles, "[]"))
	item.Platforms = []byte(nullText(platforms, "[]"))
	item.Source = nullText(source, "")
	item.Install = nullText(install, "")
	item.Auth = nullText(auth, "")
	item.Notes = nullText(notes, "")
	item.Origin = nullText(origin, "github")
	item.CreatedAt = nullText(createdAt, "")
	item.UpdatedAt = nullText(updatedAt, "")
	return item, nil
}

const mcpSelect = `SELECT coalesce(account_id,''), id, coalesce(slug,''), coalesce(name,''), coalesce(kind,'mcp'), coalesce(status,'adopted'), coalesce(capability_json,'[]'), coalesce(roles_json,'[]'), coalesce(platforms_json,'[]'), coalesce(source,''), coalesce(install,''), coalesce(auth,''), coalesce(notes,''), coalesce(origin,'github'), coalesce(created_at,''), coalesce(updated_at,'') FROM mcps`

func (p *Postgres) MCP(ctx context.Context, accountID, idOrSlug string) (MCP, error) {
	item, err := scanMCP(p.pool.QueryRow(ctx, mcpSelect+` WHERE (account_id=$1 OR account_id='shared') AND (id=$2 OR slug=$2) ORDER BY CASE WHEN account_id=$1 THEN 0 ELSE 1 END LIMIT 1`, accountID, idOrSlug))
	return item, err
}

func (p *Postgres) ListMCPs(ctx context.Context, accountID string) ([]MCP, error) {
	rows, _, err := p.ListMCPsFiltered(ctx, MCPFilter{AccountID: accountID})
	return rows, err
}

func (p *Postgres) ListMCPsFiltered(ctx context.Context, f MCPFilter) ([]MCP, int, error) {
	q := mcpSelect + ` WHERE (account_id=$1 OR account_id='shared')`
	args := []any{f.AccountID}
	if f.Status != "" {
		args = append(args, f.Status)
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if f.Kind != "" {
		args = append(args, f.Kind)
		q += fmt.Sprintf(" AND kind=$%d", len(args))
	}
	if f.Query != "" {
		args = append(args, "%"+strings.ToLower(f.Query)+"%")
		n := len(args)
		q += fmt.Sprintf(" AND (lower(name) LIKE $%d OR lower(slug) LIKE $%d OR lower(id) LIKE $%d OR lower(source) LIKE $%d)", n, n, n, n)
	}
	countQ := "SELECT count(*) FROM (" + q + ") AS filtered"
	var total int
	if err := p.pool.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q += ` ORDER BY name ASC`
	if f.Limit > 0 {
		args = append(args, f.Limit)
		q += fmt.Sprintf(" LIMIT $%d", len(args))
		if f.Offset > 0 {
			args = append(args, f.Offset)
			q += fmt.Sprintf(" OFFSET $%d", len(args))
		}
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []MCP
	for rows.Next() {
		item, err := scanMCP(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

func (p *Postgres) SaveRecording(ctx context.Context, r Recording) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO skill_recordings (id, account_id, skill_id, submitter_user_id, origin, body, status, proctor_note, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO UPDATE SET status=EXCLUDED.status, proctor_note=EXCLUDED.proctor_note, body=EXCLUDED.body`,
		r.ID, r.AccountID, r.SkillID, r.SubmitterID, r.Origin, r.Body, r.Status, r.Note, r.CreatedAt)
	return err
}

func scanRecording(row pgx.Row) (Recording, error) {
	var r Recording
	err := row.Scan(&r.ID, &r.AccountID, &r.SkillID, &r.SubmitterID, &r.Origin, &r.Body, &r.Status, &r.Note, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Recording{}, ErrNotFound
	}
	return r, err
}

func (p *Postgres) Recording(ctx context.Context, id string) (Recording, error) {
	return scanRecording(p.pool.QueryRow(ctx, `SELECT id, account_id, skill_id, submitter_user_id, origin, body, status, proctor_note, created_at FROM skill_recordings WHERE id=$1`, id))
}

func (p *Postgres) ListRecordings(ctx context.Context, accountID, status string) ([]Recording, error) {
	q := `SELECT id, account_id, skill_id, submitter_user_id, origin, body, status, proctor_note, created_at FROM skill_recordings WHERE account_id=$1`
	args := []any{accountID}
	if status != "" {
		args = append(args, status)
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recording
	for rows.Next() {
		r, err := scanRecording(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) SavePresence(ctx context.Context, pr Presence) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO presence (account_id, user_id, status, task_id, last_heartbeat, user_agent)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (account_id, user_id) DO UPDATE SET status=EXCLUDED.status, task_id=EXCLUDED.task_id, last_heartbeat=EXCLUDED.last_heartbeat, user_agent=EXCLUDED.user_agent`,
		pr.AccountID, pr.UserID, pr.Status, pr.TaskID, pr.LastBeat, pr.UserAgent)
	return err
}

func (p *Postgres) ListPresence(ctx context.Context, accountID string) ([]Presence, error) {
	rows, err := p.pool.Query(ctx, `SELECT account_id, user_id, status, task_id, last_heartbeat, user_agent FROM presence WHERE account_id=$1`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Presence
	for rows.Next() {
		var pr Presence
		if err := rows.Scan(&pr.AccountID, &pr.UserID, &pr.Status, &pr.TaskID, &pr.LastBeat, &pr.UserAgent); err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}

func (p *Postgres) AddBurn(ctx context.Context, b Burn) (Burn, error) {
	err := p.pool.QueryRow(ctx, `
		INSERT INTO token_burn (account_id, ts, tool_name, skill, lane, prompt_tokens, completion_tokens, total_tokens, cost_usd, job_id, actor_role, actor)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		b.AccountID, b.TS, b.ToolName, b.Skill, b.Lane, b.PromptTokens, b.CompletionTokens, b.TotalTokens, b.CostUSD, b.JobID, b.ActorRole, b.Actor).Scan(&b.ID)
	return b, err
}

func (p *Postgres) ListBurns(ctx context.Context, accountID string, limit int) ([]Burn, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := p.pool.Query(ctx, `SELECT id, account_id, ts, tool_name, skill, lane, prompt_tokens, completion_tokens, total_tokens, cost_usd, job_id, actor_role, actor FROM token_burn WHERE account_id=$1 ORDER BY id DESC LIMIT $2`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Burn
	for rows.Next() {
		var b Burn
		if err := rows.Scan(&b.ID, &b.AccountID, &b.TS, &b.ToolName, &b.Skill, &b.Lane, &b.PromptTokens, &b.CompletionTokens, &b.TotalTokens, &b.CostUSD, &b.JobID, &b.ActorRole, &b.Actor); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (p *Postgres) SavePeer(ctx context.Context, peer Peer) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO a2a_peers (id, account_id, name, url, created_at) VALUES ($1,$2,$3,$4,$5)`,
		peer.ID, peer.AccountID, peer.Name, peer.URL, peer.CreatedAt)
	return err
}

func (p *Postgres) ListPeers(ctx context.Context, accountID string) ([]Peer, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, account_id, name, url, created_at FROM a2a_peers WHERE account_id=$1`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Peer
	for rows.Next() {
		var peer Peer
		if err := rows.Scan(&peer.ID, &peer.AccountID, &peer.Name, &peer.URL, &peer.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, peer)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveTask(ctx context.Context, t Task) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO a2a_tasks (id, account_id, track, state, payload_json, created_at) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET state=EXCLUDED.state, track=EXCLUDED.track, payload_json=EXCLUDED.payload_json`,
		t.ID, t.AccountID, t.Track, t.State, rawOr(t.Payload, "{}"), t.CreatedAt)
	return err
}

func (p *Postgres) Task(ctx context.Context, accountID, id string) (Task, error) {
	var t Task
	var payload string
	err := p.pool.QueryRow(ctx, `SELECT id, account_id, track, state, payload_json, created_at FROM a2a_tasks WHERE account_id=$1 AND id=$2`, accountID, id).
		Scan(&t.ID, &t.AccountID, &t.Track, &t.State, &payload, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	t.Payload = []byte(payload)
	return t, err
}

func (p *Postgres) ListTasks(ctx context.Context, accountID string, limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `SELECT id, account_id, track, state, payload_json, created_at FROM a2a_tasks WHERE account_id=$1 ORDER BY created_at DESC LIMIT $2`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var t Task
		var payload string
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Track, &t.State, &payload, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.Payload = []byte(payload)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) PutKV(ctx context.Context, key, value, at string) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO hub_kv (key, value, updated_at) VALUES ($1,$2,$3) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=EXCLUDED.updated_at`, key, value, at)
	return err
}

func (p *Postgres) GetKV(ctx context.Context, key string) (string, error) {
	var value string
	err := p.pool.QueryRow(ctx, `SELECT value FROM hub_kv WHERE key=$1`, key).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return value, err
}

func (p *Postgres) SaveOAuthClient(ctx context.Context, c OAuthClient) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO oauth_clients (id, name, redirects_json, auth_method, secret_hash, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, redirects_json=EXCLUDED.redirects_json, auth_method=EXCLUDED.auth_method, secret_hash=EXCLUDED.secret_hash`,
		c.ID, c.Name, rawOr(c.Redirects, "[]"), c.AuthMethod, c.SecretHash, c.CreatedAt)
	return err
}

func (p *Postgres) OAuthClient(ctx context.Context, id string) (OAuthClient, error) {
	var c OAuthClient
	var redirects string
	err := p.pool.QueryRow(ctx, `SELECT id,name,redirects_json,auth_method,secret_hash,created_at FROM oauth_clients WHERE id=$1`, id).Scan(&c.ID, &c.Name, &redirects, &c.AuthMethod, &c.SecretHash, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthClient{}, ErrNotFound
	}
	c.Redirects = []byte(redirects)
	return c, err
}

func (p *Postgres) ListOAuthClients(ctx context.Context) ([]OAuthClient, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, name, redirects_json, auth_method, secret_hash, created_at FROM oauth_clients`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OAuthClient
	for rows.Next() {
		var c OAuthClient
		var redirects string
		if err := rows.Scan(&c.ID, &c.Name, &redirects, &c.AuthMethod, &c.SecretHash, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.Redirects = []byte(redirects)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveOAuthCode(ctx context.Context, c OAuthCode) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO oauth_codes (hash, client_id, account_id, user_id, redirect, challenge, scope, expires_at, used_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (hash) DO UPDATE SET used_at=EXCLUDED.used_at`,
		c.Hash, c.ClientID, c.AccountID, c.UserID, c.Redirect, c.Challenge, c.Scope, c.ExpiresAt, c.UsedAt)
	return err
}

func (p *Postgres) ConsumeOAuthCode(ctx context.Context, hash, at string) (OAuthCode, error) {
	var c OAuthCode
	err := p.pool.QueryRow(ctx, `UPDATE oauth_codes SET used_at=$2 WHERE hash=$1 AND used_at='' AND expires_at >= $2 RETURNING hash,client_id,account_id,user_id,redirect,challenge,scope,expires_at,used_at`, hash, at).Scan(&c.Hash, &c.ClientID, &c.AccountID, &c.UserID, &c.Redirect, &c.Challenge, &c.Scope, &c.ExpiresAt, &c.UsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthCode{}, ErrNotFound
	}
	return c, err
}

func (p *Postgres) ListOAuthCodes(ctx context.Context) ([]OAuthCode, error) {
	rows, err := p.pool.Query(ctx, `SELECT hash, client_id, account_id, user_id, redirect, challenge, scope, expires_at, used_at FROM oauth_codes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OAuthCode
	for rows.Next() {
		var c OAuthCode
		if err := rows.Scan(&c.Hash, &c.ClientID, &c.AccountID, &c.UserID, &c.Redirect, &c.Challenge, &c.Scope, &c.ExpiresAt, &c.UsedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) DeleteOAuthCode(ctx context.Context, hash string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM oauth_codes WHERE hash=$1`, hash)
	return err
}

func (p *Postgres) SaveOAuthGrant(ctx context.Context, g OAuthGrant) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO oauth_grants (id, account_id, user_id, client_id, client_name, scope, access_hash, refresh_hash, previous_refresh_hash, access_expires_at, refresh_expires_at, session_id, revoked_at, last_used_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (id) DO UPDATE SET
			client_name=EXCLUDED.client_name, access_hash=EXCLUDED.access_hash, refresh_hash=EXCLUDED.refresh_hash,
			previous_refresh_hash=EXCLUDED.previous_refresh_hash, access_expires_at=EXCLUDED.access_expires_at,
			refresh_expires_at=EXCLUDED.refresh_expires_at, session_id=EXCLUDED.session_id, revoked_at=EXCLUDED.revoked_at, last_used_at=EXCLUDED.last_used_at`,
		g.ID, g.AccountID, g.UserID, g.ClientID, g.ClientName, g.Scope, g.AccessHash, g.RefreshHash, g.PreviousRefreshHash, g.AccessExpiresAt, g.RefreshExpiresAt, g.SessionID, g.RevokedAt, g.LastUsedAt)
	return err
}

func scanOAuthGrant(row pgx.Row) (OAuthGrant, error) {
	var g OAuthGrant
	err := row.Scan(&g.ID, &g.AccountID, &g.UserID, &g.ClientID, &g.ClientName, &g.Scope, &g.AccessHash, &g.RefreshHash, &g.PreviousRefreshHash, &g.AccessExpiresAt, &g.RefreshExpiresAt, &g.SessionID, &g.RevokedAt, &g.LastUsedAt)
	return g, err
}

func (p *Postgres) OAuthGrantByAccessHash(ctx context.Context, hash, at string) (OAuthGrant, error) {
	g, err := scanOAuthGrant(p.pool.QueryRow(ctx, `UPDATE oauth_grants SET last_used_at=$2 WHERE access_hash=$1 AND revoked_at='' AND access_expires_at >= $2 RETURNING id,account_id,user_id,client_id,client_name,scope,access_hash,refresh_hash,previous_refresh_hash,access_expires_at,refresh_expires_at,session_id,revoked_at,last_used_at`, hash, at))
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthGrant{}, ErrNotFound
	}
	return g, err
}

func (p *Postgres) RotateOAuthGrant(ctx context.Context, clientID, presented string, replacement OAuthGrant, at string) (OAuthGrant, bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return OAuthGrant{}, false, err
	}
	defer tx.Rollback(ctx)
	current, err := scanOAuthGrant(tx.QueryRow(ctx, `SELECT id,account_id,user_id,client_id,client_name,scope,access_hash,refresh_hash,previous_refresh_hash,access_expires_at,refresh_expires_at,session_id,revoked_at,last_used_at FROM oauth_grants WHERE client_id=$1 AND refresh_hash=$2 AND revoked_at='' AND refresh_expires_at >= $3 FOR UPDATE`, clientID, presented, at))
	if err == nil {
		replacement.ID = current.ID
		replacement.AccountID, replacement.UserID = current.AccountID, current.UserID
		replacement.ClientID, replacement.ClientName, replacement.Scope = current.ClientID, current.ClientName, current.Scope
		replacement.SessionID, replacement.PreviousRefreshHash = current.SessionID, current.RefreshHash
		_, err = tx.Exec(ctx, `INSERT INTO oauth_spent(grant_id,token_hash) VALUES($1,$2) ON CONFLICT DO NOTHING`, current.ID, current.RefreshHash)
		if err != nil {
			return OAuthGrant{}, false, err
		}
		_, err = tx.Exec(ctx, `UPDATE oauth_grants SET access_hash=$2,refresh_hash=$3,previous_refresh_hash=$4,access_expires_at=$5,refresh_expires_at=$6,last_used_at=$7 WHERE id=$1`, replacement.ID, replacement.AccessHash, replacement.RefreshHash, replacement.PreviousRefreshHash, replacement.AccessExpiresAt, replacement.RefreshExpiresAt, replacement.LastUsedAt)
		if err != nil {
			return OAuthGrant{}, false, err
		}
		if err = tx.Commit(ctx); err != nil {
			return OAuthGrant{}, false, err
		}
		return replacement, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return OAuthGrant{}, false, err
	}
	var grantID string
	err = tx.QueryRow(ctx, `SELECT g.id FROM oauth_grants g JOIN oauth_spent s ON s.grant_id=g.id WHERE g.client_id=$1 AND s.token_hash=$2 AND g.revoked_at='' AND g.refresh_expires_at >= $3 FOR UPDATE OF g`, clientID, presented, at).Scan(&grantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthGrant{}, false, ErrNotFound
	}
	if err != nil {
		return OAuthGrant{}, false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE oauth_grants SET revoked_at=$2 WHERE id=$1`, grantID, at); err != nil {
		return OAuthGrant{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return OAuthGrant{}, false, err
	}
	return OAuthGrant{}, true, nil
}

func (p *Postgres) ListOAuthGrants(ctx context.Context) ([]OAuthGrant, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, account_id, user_id, client_id, client_name, scope, access_hash, refresh_hash, previous_refresh_hash, access_expires_at, refresh_expires_at, session_id, revoked_at, last_used_at FROM oauth_grants`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OAuthGrant
	for rows.Next() {
		var g OAuthGrant
		if err := rows.Scan(&g.ID, &g.AccountID, &g.UserID, &g.ClientID, &g.ClientName, &g.Scope, &g.AccessHash, &g.RefreshHash, &g.PreviousRefreshHash, &g.AccessExpiresAt, &g.RefreshExpiresAt, &g.SessionID, &g.RevokedAt, &g.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveOAuthSpent(ctx context.Context, grantID, hash string) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO oauth_spent (grant_id, token_hash) VALUES ($1,$2) ON CONFLICT DO NOTHING`, grantID, hash)
	return err
}

func (p *Postgres) ListOAuthSpent(ctx context.Context) ([]OAuthSpent, error) {
	rows, err := p.pool.Query(ctx, `SELECT grant_id, token_hash FROM oauth_spent`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OAuthSpent
	for rows.Next() {
		var s OAuthSpent
		if err := rows.Scan(&s.GrantID, &s.Hash); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveOAuthAgent(ctx context.Context, a OAuthAgent) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO oauth_agents (grant_id, name, track, meta_json, last_seen, last_work_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (grant_id, name) DO UPDATE SET track=EXCLUDED.track, meta_json=EXCLUDED.meta_json, last_seen=EXCLUDED.last_seen, last_work_at=EXCLUDED.last_work_at`,
		a.GrantID, a.Name, a.Track, rawOr(a.Meta, "{}"), a.LastSeen, a.LastWorkAt)
	return err
}

func (p *Postgres) ListOAuthAgents(ctx context.Context) ([]OAuthAgent, error) {
	rows, err := p.pool.Query(ctx, `SELECT grant_id, name, track, meta_json, last_seen, last_work_at FROM oauth_agents`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OAuthAgent
	for rows.Next() {
		var a OAuthAgent
		var meta string
		if err := rows.Scan(&a.GrantID, &a.Name, &a.Track, &meta, &a.LastSeen, &a.LastWorkAt); err != nil {
			return nil, err
		}
		a.Meta = []byte(meta)
		out = append(out, a)
	}
	return out, rows.Err()
}

// BoardSignalUID is used only for the signed-in dashboard's own subscription.
func (p *Postgres) BoardSignalUID(ctx context.Context, userID string) (string, error) {
	return p.FirebaseUID(ctx, userID)
}

func (p *Postgres) BoardRevision(ctx context.Context, accountID string) (int64, error) {
	var rev int64
	err := p.pool.QueryRow(ctx, "SELECT coalesce((SELECT revision FROM board_sync_outbox WHERE account_id=$1),0)", accountID).Scan(&rev)
	return rev, err
}
