package sqlstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// minimal fake driver recognizing the statements the store issues
type fakeDB struct {
	mu         sync.Mutex
	rows       map[string][3]any // chat:user -> state, data, updated
	migVersion int64
	log        []string
}

type fconn struct{ db *fakeDB }
type fstmt struct {
	db *fakeDB
	q  string
}
type frows struct {
	vals  []driver.Value
	done  bool
	cols  []string
	multi []driver.Value
}

func (c fconn) Prepare(q string) (driver.Stmt, error) { return fstmt{c.db, q}, nil }
func (c fconn) Close() error                          { return nil }

type ftx struct{}

func (ftx) Commit() error   { return nil }
func (ftx) Rollback() error { return nil }

func (c fconn) Begin() (driver.Tx, error) { return ftx{}, nil }
func (s fstmt) Close() error              { return nil }
func (s fstmt) NumInput() int             { return -1 }

func (s fstmt) Exec(a []driver.Value) (driver.Result, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	s.db.log = append(s.db.log, s.q)
	switch {
	case strings.HasPrefix(s.q, "CREATE"):
	case strings.HasPrefix(s.q, "INSERT INTO") && strings.Contains(s.q, "_migrations"):
		if v, ok := a[0].(int64); ok && v > s.db.migVersion {
			s.db.migVersion = v
		}
	case strings.HasPrefix(s.q, "INSERT"):
		s.db.rows[fmt.Sprint(a[0], ":", a[1])] = [3]any{a[2], a[3], a[4]}
	case strings.HasPrefix(s.q, "DELETE") && strings.Contains(s.q, "user_id"):
		delete(s.db.rows, fmt.Sprint(a[0], ":", a[1]))
	case strings.HasPrefix(s.q, "DELETE"):
		cut := a[0].(time.Time)
		for k, r := range s.db.rows {
			if r[2].(time.Time).Before(cut) {
				delete(s.db.rows, k)
			}
		}
	}
	return driver.RowsAffected(1), nil
}

func (s fstmt) Query(a []driver.Value) (driver.Rows, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if strings.HasPrefix(s.q, "SELECT COALESCE(MAX(version)") {
		return &frows{cols: []string{"version"}, vals: []driver.Value{s.db.migVersion}}, nil
	}
	if strings.HasPrefix(s.q, "SELECT user_id") {
		ids := []driver.Value{}
		for k := range s.db.rows {
			var c, u int64
			fmt.Sscanf(k, "%d:%d", &c, &u)
			if c == a[0].(int64) {
				ids = append(ids, u)
			}
		}
		return &frows{cols: []string{"user_id"}, multi: ids}, nil
	}
	r, ok := s.db.rows[fmt.Sprint(a[0], ":", a[1])]
	if !ok {
		return &frows{done: true}, nil
	}
	return &frows{vals: []driver.Value{r[0], []byte(r[1].(string)), r[2]}}, nil
}

func (r *frows) Columns() []string {
	if r.cols != nil {
		return r.cols
	}
	return []string{"state", "data", "updated_at"}
}
func (r *frows) Close() error { return nil }
func (r *frows) Next(dest []driver.Value) error {
	if r.multi != nil {
		if len(r.multi) == 0 {
			return io.EOF
		}
		dest[0], r.multi = r.multi[0], r.multi[1:]
		return nil
	}
	if r.done {
		return io.EOF
	}
	copy(dest, r.vals)
	r.done = true
	return nil
}

type fdrv struct{ db *fakeDB }

func (d fdrv) Open(string) (driver.Conn, error) { return fconn{d.db}, nil }

func open(t *testing.T) (*sql.DB, *fakeDB) {
	t.Helper()
	f := &fakeDB{rows: map[string][3]any{}}
	name := "fake-" + t.Name()
	sql.Register(name, fdrv{f})
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, f
}

func TestPostgresRoundTrip(t *testing.T) {
	db, f := open(t)
	st := New(db)
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key := gobale.SessionKey{Chat: 5, User: 6}
	if d, err := st.Load(ctx, key); err != nil || d != nil {
		t.Fatalf("%v %v", d, err)
	}
	if err := st.Save(ctx, key, &gobale.SessionData{State: "x", Data: map[string]any{"a": 1}}); err != nil {
		t.Fatal(err)
	}
	d, err := st.Load(ctx, key)
	if err != nil || d == nil || d.State != "x" || d.Data["a"] != float64(1) {
		t.Fatalf("%+v %v", d, err)
	}
	joined := strings.Join(f.log, "\n")
	if !strings.Contains(joined, "JSONB") || !strings.Contains(joined, "$5") || !strings.Contains(joined, "ON CONFLICT") {
		t.Fatalf("postgres SQL expected:\n%s", joined)
	}
	if err := st.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.Load(ctx, key); d != nil {
		t.Fatal("not deleted")
	}
}

func TestSQLiteDialectAndTTLAndCleanup(t *testing.T) {
	db, f := open(t)
	st := New(db, WithDialect(SQLite), TTL(time.Hour), Table("sess"))
	ctx := context.Background()
	_ = st.Migrate(ctx)
	key := gobale.SessionKey{Chat: 1, User: 1}
	_ = st.Save(ctx, key, &gobale.SessionData{State: "s"})
	if !strings.Contains(strings.Join(f.log, "\n"), "VALUES (?, ?, ?, ?, ?)") {
		t.Fatal("sqlite placeholders expected")
	}
	// age the row beyond the ttl
	f.mu.Lock()
	r := f.rows["1:1"]
	r[2] = time.Now().Add(-2 * time.Hour)
	f.rows["1:1"] = r
	f.mu.Unlock()
	if d, _ := st.Load(ctx, key); d != nil {
		t.Fatal("expired session must be hidden")
	}
	if n, err := st.Cleanup(ctx, time.Hour); err != nil || n != 1 {
		t.Fatalf("cleanup %d %v", n, err)
	}
}

func TestMySQLDialectAndVersionedMigrations(t *testing.T) {
	db, f := open(t)
	st := New(db, WithDialect(MySQL))
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err := st.SchemaVersion(ctx); err != nil || v != 2 {
		t.Fatalf("version=%d err=%v", v, err)
	}
	// second Migrate must be a no-op for already applied versions (no duplicate CREATE INDEX on MySQL)
	before := len(f.log)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range f.log[before:] {
		if strings.HasPrefix(q, "CREATE INDEX") {
			t.Fatalf("migration v2 ran twice: %s", q)
		}
	}

	key := gobale.SessionKey{Chat: 9, User: 8}
	if err := st.Save(ctx, key, &gobale.SessionData{State: "ok", Data: map[string]any{"k": "v"}}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.log, "\n")
	if !strings.Contains(joined, "ON DUPLICATE KEY UPDATE") || !strings.Contains(joined, "LONGTEXT") {
		t.Fatalf("mysql SQL expected:\n%s", joined)
	}

	// MySQL DATETIME(6) string without timezone parses cleanly
	f.mu.Lock()
	r := f.rows["9:8"]
	r[2] = "2026-12-20 10:20:30.123456"
	f.rows["9:8"] = r
	f.mu.Unlock()
	d, err := st.Load(ctx, key)
	if err != nil || d == nil || d.Updated.IsZero() {
		t.Fatalf("mysql timestamp parse failed: %+v %v", d, err)
	}
}

func TestInvalidTableRejected(t *testing.T) {
	db, _ := open(t)
	st := New(db, Table("x; DROP TABLE users"))
	if err := st.Migrate(context.Background()); err == nil {
		t.Fatal("injection-shaped table name must be rejected")
	}
}

func TestListAndReservedNamespaceSurvivesTTL(t *testing.T) {
	db, f := open(t)
	st := New(db, TTL(time.Hour))
	ctx := context.Background()
	ns := gobale.Namespace(1)
	for _, u := range []int64{3, 1} {
		_ = st.Save(ctx, gobale.SessionKey{Chat: ns, User: u}, &gobale.SessionData{State: "x"})
	}
	ids, err := st.List(ctx, ns)
	if err != nil || len(ids) != 2 {
		t.Fatalf("%v %v", ids, err)
	}
	f.mu.Lock()
	for k, r := range f.rows {
		r[2] = time.Now().Add(-48 * time.Hour)
		f.rows[k] = r
	}
	f.mu.Unlock()
	if d, _ := st.Load(ctx, gobale.SessionKey{Chat: ns, User: 1}); d == nil {
		t.Fatal("reserved namespace records must not expire")
	}
}
