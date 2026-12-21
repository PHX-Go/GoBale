//go:build integration

package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale"
)

// To run against a real database without adding drivers to go.mod, link your driver in a temporary test
// or run from a downstream module and set:
//
//	SQL_DRIVER=pgx SQL_DSN="postgres://..." SQL_DIALECT=postgres go test -tags=integration -v ./store/sqlstore/...
func TestIntegrationSQLStore(t *testing.T) {
	driver := os.Getenv("SQL_DRIVER")
	dsn := os.Getenv("SQL_DSN")
	if driver == "" || dsn == "" {
		t.Skip("set SQL_DRIVER and SQL_DSN to run sqlstore integration test")
	}
	if !slices.Contains(sql.Drivers(), driver) {
		t.Skipf("SQL driver %q is not linked into this test binary (available: %v)", driver, sql.Drivers())
	}

	var dialect Dialect
	switch strings.ToLower(os.Getenv("SQL_DIALECT")) {
	case "", "postgres", "pg":
		dialect = Postgres
	case "sqlite", "sqlite3":
		dialect = SQLite
	case "mysql":
		dialect = MySQL
	default:
		t.Fatalf("unknown SQL_DIALECT %q", os.Getenv("SQL_DIALECT"))
	}

	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping failed: %v", err)
	}

	table := fmt.Sprintf("gobale_it_%d", time.Now().Unix()%100000)
	st := New(db, Table(table), WithDialect(dialect), TTL(250*time.Millisecond))
	t.Cleanup(func() {
		_, _ = db.Exec("DROP TABLE IF EXISTS " + table)
		_, _ = db.Exec("DROP TABLE IF EXISTS " + table + "_migrations")
	})

	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("first Migrate: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if v, err := st.SchemaVersion(ctx); err != nil || v != 2 {
		t.Fatalf("SchemaVersion=%d err=%v", v, err)
	}

	key := gobale.SessionKey{Chat: 10, User: 20}
	if err := st.Save(ctx, key, &gobale.SessionData{
		State: "step1",
		Data:  map[string]any{"name": "امیر", "n": 42},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(ctx, key, &gobale.SessionData{
		State: "step2",
		Data:  map[string]any{"name": "امیر", "n": 99},
	}); err != nil {
		t.Fatalf("upsert failed: %v", err)
	}
	d, err := st.Load(ctx, key)
	if err != nil || d == nil || d.State != "step2" {
		t.Fatalf("load=%+v err=%v", d, err)
	}

	ns := gobale.Namespace(1)
	rk := gobale.SessionKey{Chat: ns, User: 5}
	if err := st.Save(ctx, rk, &gobale.SessionData{State: "kept"}); err != nil {
		t.Fatal(err)
	}

	time.Sleep(350 * time.Millisecond)
	if expired, err := st.Load(ctx, key); err != nil || expired != nil {
		t.Fatalf("expected expired session to be hidden: %+v %v", expired, err)
	}
	if kept, err := st.Load(ctx, rk); err != nil || kept == nil {
		t.Fatalf("reserved namespace must survive TTL: %+v %v", kept, err)
	}

	ids, err := st.List(ctx, ns)
	if err != nil || len(ids) != 1 || ids[0] != 5 {
		t.Fatalf("List=%v err=%v", ids, err)
	}

	removed, err := st.Cleanup(ctx, 200*time.Millisecond)
	if err != nil || removed != 1 {
		t.Fatalf("Cleanup removed=%d err=%v", removed, err)
	}
	if kept, err := st.Load(ctx, rk); err != nil || kept == nil {
		t.Fatalf("Cleanup must never delete reserved namespaces: %+v %v", kept, err)
	}
	if err := st.Delete(ctx, rk); err != nil {
		t.Fatal(err)
	}
}
