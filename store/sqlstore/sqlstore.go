// Package sqlstore persists GoBale sessions through database/sql.
//
// It has no third-party dependency: bring your own driver. Supported dialects are Postgres (default), SQLite and MySQL.
// For PostgreSQL with pgx use:
//
//	pool, _ := pgxpool.New(ctx, dsn)
//	db := stdlib.OpenDBFromPool(pool) // github.com/jackc/pgx/v5/stdlib
//	st := sqlstore.New(db)            // sqlstore.Postgres is the default dialect
//	_ = st.Migrate(ctx)
//	bot := gobale.New(token).Store(st).MustGo()
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Dialect selects placeholder style, column types and upsert syntax
type Dialect int

const (
	// Postgres uses $1 placeholders, JSONB / TIMESTAMPTZ columns and ON CONFLICT upserts
	Postgres Dialect = iota
	// SQLite uses ? placeholders, TEXT columns and ON CONFLICT upserts
	SQLite
	// MySQL uses ? placeholders, LONGTEXT / DATETIME(6) columns and ON DUPLICATE KEY UPDATE
	MySQL
)

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,48}$`)

// Store implements gobale.Store on top of a *sql.DB
type Store struct {
	db      *sql.DB
	table   string
	dialect Dialect
	ttl     time.Duration
	timeout time.Duration
	err     error
}

// Option customizes a Store
type Option func(*Store)

// Table sets the table name (default gobale_sessions)
func Table(name string) Option {
	return func(s *Store) {
		if !identRe.MatchString(name) {
			s.err = fmt.Errorf("sqlstore: invalid table name %q", name)
			return
		}
		s.table = name
	}
}

// WithDialect picks the SQL dialect (default Postgres)
func WithDialect(d Dialect) Option { return func(s *Store) { s.dialect = d } }

// TTL hides sessions not updated within d; use Cleanup to delete them physically
func TTL(d time.Duration) Option { return func(s *Store) { s.ttl = d } }

// Timeout bounds every query (default 5s)
func Timeout(d time.Duration) Option { return func(s *Store) { s.timeout = d } }

// New creates a store; call Migrate once at startup
func New(db *sql.DB, opts ...Option) *Store {
	s := &Store{db: db, table: "gobale_sessions", timeout: 5 * time.Second}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *Store) ph(n int) string {
	if s.dialect == Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s *Store) ctx(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, s.timeout)
}

func (s *Store) migTable() string { return s.table + "_migrations" }

func (s *Store) tsDef() (ts, now string) {
	switch s.dialect {
	case Postgres:
		return "TIMESTAMPTZ", "now()"
	case MySQL:
		return "DATETIME(6)", "CURRENT_TIMESTAMP(6)"
	default:
		return "TIMESTAMP", "CURRENT_TIMESTAMP"
	}
}

func (s *Store) createSessionsSQL() string {
	ts, now := s.tsDef()
	switch s.dialect {
	case Postgres:
		return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
	chat_id BIGINT NOT NULL,
	user_id BIGINT NOT NULL,
	state TEXT NOT NULL DEFAULT '',
	data JSONB NOT NULL DEFAULT '{}',
	updated_at %s NOT NULL DEFAULT %s,
	PRIMARY KEY (chat_id, user_id))`, s.table, ts, now)
	case MySQL:
		return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
	chat_id BIGINT NOT NULL,
	user_id BIGINT NOT NULL,
	state VARCHAR(255) NOT NULL DEFAULT '',
	data LONGTEXT NOT NULL,
	updated_at %s NOT NULL DEFAULT %s,
	PRIMARY KEY (chat_id, user_id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`, s.table, ts, now)
	default:
		return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
	chat_id BIGINT NOT NULL,
	user_id BIGINT NOT NULL,
	state TEXT NOT NULL DEFAULT '',
	data TEXT NOT NULL DEFAULT '{}',
	updated_at %s NOT NULL DEFAULT %s,
	PRIMARY KEY (chat_id, user_id))`, s.table, ts, now)
	}
}

func (s *Store) createUpdatedIndexSQL() string {
	idx := "idx_" + s.table + "_updated"
	if s.dialect == MySQL {
		return fmt.Sprintf("CREATE INDEX %s ON %s (updated_at)", idx, s.table)
	}
	return fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s (updated_at)", idx, s.table)
}

// Migrate creates the sessions table and applies pending versioned schema migrations
func (s *Store) Migrate(ctx context.Context) error {
	if s.err != nil {
		return s.err
	}
	ts, now := s.tsDef()
	migDDL := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
	version INT NOT NULL PRIMARY KEY,
	applied_at %s NOT NULL DEFAULT %s)`, s.migTable(), ts, now)
	c, cancel := s.ctx(ctx)
	_, err := s.db.ExecContext(c, migDDL)
	cancel()
	if err != nil {
		return err
	}

	cur, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}

	steps := []struct {
		version int
		sql     string
	}{
		{version: 1, sql: s.createSessionsSQL()},
		{version: 2, sql: s.createUpdatedIndexSQL()},
	}
	for _, st := range steps {
		if st.version <= cur {
			continue
		}
		ins := fmt.Sprintf("INSERT INTO %s (version, applied_at) VALUES (%s, %s)", s.migTable(), s.ph(1), s.ph(2))
		if s.dialect == MySQL {
			// MySQL auto-commits DDL statements, so execute directly
			sc, scancel := s.ctx(ctx)
			_, err := s.db.ExecContext(sc, st.sql)
			scancel()
			if err != nil {
				return err
			}
			ic, icancel := s.ctx(ctx)
			_, err = s.db.ExecContext(ic, ins, st.version, time.Now().UTC())
			icancel()
			if err != nil {
				return err
			}
			continue
		}
		tc, tcancel := s.ctx(ctx)
		tx, err := s.db.BeginTx(tc, nil)
		if err != nil {
			tcancel()
			return err
		}
		if _, err := tx.ExecContext(tc, st.sql); err != nil {
			_ = tx.Rollback()
			tcancel()
			return err
		}
		if _, err := tx.ExecContext(tc, ins, st.version, time.Now().UTC()); err != nil {
			_ = tx.Rollback()
			tcancel()
			return err
		}
		err = tx.Commit()
		tcancel()
		if err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion returns the highest applied migration version (0 if none)
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	c, cancel := s.ctx(ctx)
	defer cancel()
	q := fmt.Sprintf("SELECT COALESCE(MAX(version), 0) FROM %s", s.migTable())
	var v int
	if err := s.db.QueryRowContext(c, q).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

// Load implements gobale.Store
func (s *Store) Load(ctx context.Context, key gobale.SessionKey) (*gobale.SessionData, error) {
	if s.err != nil {
		return nil, s.err
	}
	q := fmt.Sprintf("SELECT state, data, updated_at FROM %s WHERE chat_id = %s AND user_id = %s", s.table, s.ph(1), s.ph(2))
	c, cancel := s.ctx(ctx)
	defer cancel()
	var (
		state string
		raw   []byte
		upd   any
	)
	err := s.db.QueryRowContext(c, q, key.Chat, key.User).Scan(&state, &raw, &upd)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t := toTime(upd)
	if s.ttl > 0 && !gobale.IsReserved(key.Chat) && !t.IsZero() && time.Since(t) > s.ttl {
		return nil, nil
	}
	d := &gobale.SessionData{State: state, Updated: t}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &d.Data); err != nil {
			return nil, fmt.Errorf("sqlstore: corrupt data for %s: %w", key, err)
		}
	}
	return d, nil
}

// LoadAll implements gobale.BatchLoader by fetching every record under chat in a single query
func (s *Store) LoadAll(ctx context.Context, chat int64) (map[int64]*gobale.SessionData, error) {
	if s.err != nil {
		return nil, s.err
	}
	q := fmt.Sprintf("SELECT user_id, state, data, updated_at FROM %s WHERE chat_id = %s ORDER BY user_id", s.table, s.ph(1))
	c, cancel := s.ctx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(c, q, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reserved := gobale.IsReserved(chat)
	out := map[int64]*gobale.SessionData{}
	for rows.Next() {
		var (
			uid   int64
			state string
			raw   []byte
			upd   any
		)
		if err := rows.Scan(&uid, &state, &raw, &upd); err != nil {
			return nil, err
		}
		t := toTime(upd)
		if s.ttl > 0 && !reserved && !t.IsZero() && time.Since(t) > s.ttl {
			continue
		}
		d := &gobale.SessionData{State: state, Updated: t}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &d.Data); err != nil {
				return nil, fmt.Errorf("sqlstore: corrupt data for %d:%d: %w", chat, uid, err)
			}
		}
		out[uid] = d
	}
	return out, rows.Err()
}

// Save implements gobale.Store with a dialect-appropriate upsert
func (s *Store) Save(ctx context.Context, key gobale.SessionKey, d *gobale.SessionData) error {
	if s.err != nil {
		return s.err
	}
	raw, err := json.Marshal(d.Data)
	if err != nil {
		return err
	}
	if d.Data == nil {
		raw = []byte("{}")
	}
	var q string
	if s.dialect == MySQL {
		q = fmt.Sprintf(`INSERT INTO %s (chat_id, user_id, state, data, updated_at) VALUES (?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE state = VALUES(state), data = VALUES(data), updated_at = VALUES(updated_at)`, s.table)
	} else {
		q = fmt.Sprintf(`INSERT INTO %s (chat_id, user_id, state, data, updated_at) VALUES (%s, %s, %s, %s, %s)
ON CONFLICT (chat_id, user_id) DO UPDATE SET state = excluded.state, data = excluded.data, updated_at = excluded.updated_at`,
			s.table, s.ph(1), s.ph(2), s.ph(3), s.ph(4), s.ph(5))
	}
	c, cancel := s.ctx(ctx)
	defer cancel()
	_, err = s.db.ExecContext(c, q, key.Chat, key.User, d.State, string(raw), time.Now().UTC())
	return err
}

// Delete implements gobale.Store
func (s *Store) Delete(ctx context.Context, key gobale.SessionKey) error {
	if s.err != nil {
		return s.err
	}
	q := fmt.Sprintf("DELETE FROM %s WHERE chat_id = %s AND user_id = %s", s.table, s.ph(1), s.ph(2))
	c, cancel := s.ctx(ctx)
	defer cancel()
	_, err := s.db.ExecContext(c, q, key.Chat, key.User)
	return err
}

// Cleanup physically removes sessions not updated for olderThan and returns how many
func (s *Store) Cleanup(ctx context.Context, olderThan time.Duration) (int64, error) {
	if s.err != nil {
		return 0, s.err
	}
	q := fmt.Sprintf("DELETE FROM %s WHERE updated_at < %s AND chat_id > %d", s.table, s.ph(1), gobale.NamespaceBase)
	c, cancel := s.ctx(ctx)
	defer cancel()
	res, err := s.db.ExecContext(c, q, time.Now().UTC().Add(-olderThan))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StartCleanup runs Cleanup every interval until ctx ends
func (s *Store) StartCleanup(ctx context.Context, every, olderThan time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_, _ = s.Cleanup(ctx, olderThan)
			}
		}
	}()
}

func toTime(v any) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t
	case string:
		for _, l := range []string{
			time.RFC3339Nano,
			"2006-01-02 15:04:05.999999999-07:00",
			"2006-01-02 15:04:05.999999999",
			"2006-01-02 15:04:05",
		} {
			if p, err := time.Parse(l, t); err == nil {
				return p
			}
		}
	case []byte:
		return toTime(string(t))
	}
	return time.Time{}
}

// List implements gobale.Lister
func (s *Store) List(ctx context.Context, chat int64) ([]int64, error) {
	if s.err != nil {
		return nil, s.err
	}
	q := fmt.Sprintf("SELECT user_id FROM %s WHERE chat_id = %s ORDER BY user_id", s.table, s.ph(1))
	c, cancel := s.ctx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(c, q, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
