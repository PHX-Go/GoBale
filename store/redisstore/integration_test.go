//go:build integration

package redisstore

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale"
)

func openRealRedis(t *testing.T) *Conn {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	explicit := addr != ""
	if !explicit {
		addr = "127.0.0.1:6379"
	}
	conn := Dial(addr, Options{
		Password:    os.Getenv("REDIS_PASSWORD"),
		DialTimeout: 2 * time.Second,
		IOTimeout:   2 * time.Second,
	})
	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	pong, err := conn.Do(ctx, "PING")
	if err != nil {
		if !explicit {
			t.Skipf("real Redis not reachable at %s: %v", addr, err)
		}
		t.Fatalf("failed to ping Redis at %s: %v", addr, err)
	}
	if pong != "PONG" {
		t.Fatalf("unexpected PING reply: %v", pong)
	}
	return conn
}

func TestIntegrationRedisStore(t *testing.T) {
	conn := openRealRedis(t)
	prefix := fmt.Sprintf("gobale:it:%d:", time.Now().UnixNano())
	st := New(conn, 250*time.Millisecond).Prefix(prefix)
	ctx := context.Background()

	t.Cleanup(func() {
		if keys, err := conn.Scan(context.Background(), prefix+"*"); err == nil {
			for _, k := range keys {
				_ = conn.Del(context.Background(), k)
			}
		}
	})

	// 1. CRUD round-trip
	k := gobale.SessionKey{Chat: 101, User: 202}
	if d, err := st.Load(ctx, k); err != nil || d != nil {
		t.Fatalf("missing load: %v %v", d, err)
	}
	if err := st.Save(ctx, k, &gobale.SessionData{
		State: "step1",
		Data:  map[string]any{"name": "سارا", "qty": 3},
	}); err != nil {
		t.Fatal(err)
	}
	d, err := st.Load(ctx, k)
	if err != nil || d == nil || d.State != "step1" || d.Data["name"] != "سارا" {
		t.Fatalf("load mismatch: %+v %v", d, err)
	}

	// 2. Reserved namespace survives TTL while regular sessions expire
	ns := gobale.Namespace(1)
	rk := gobale.SessionKey{Chat: ns, User: 7}
	if err := st.Save(ctx, rk, &gobale.SessionData{State: "keep"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(350 * time.Millisecond)
	if d, err := st.Load(ctx, k); err != nil || d != nil {
		t.Fatalf("regular key should expire: %+v %v", d, err)
	}
	if d, err := st.Load(ctx, rk); err != nil || d == nil || d.State != "keep" {
		t.Fatalf("reserved key must survive TTL: %+v %v", d, err)
	}

	// 3. List via SCAN
	_ = st.Save(ctx, gobale.SessionKey{Chat: ns, User: 3}, &gobale.SessionData{State: "keep2"})
	_, _ = st.SetOnce(ctx, "once-test", time.Second)
	ids, err := st.List(ctx, ns)
	if err != nil || len(ids) != 2 || ids[0] != 3 || ids[1] != 7 {
		t.Fatalf("List=%v err=%v", ids, err)
	}

	// 4. SetOnce & TTL
	if created, err := st.SetOnce(ctx, "k1", 150*time.Millisecond); err != nil || !created {
		t.Fatalf("first SetOnce: %v %v", created, err)
	}
	if created, err := st.SetOnce(ctx, "k1", 150*time.Millisecond); err != nil || created {
		t.Fatalf("second SetOnce must be false: %v %v", created, err)
	}
	time.Sleep(200 * time.Millisecond)
	if created, err := st.SetOnce(ctx, "k1", 150*time.Millisecond); err != nil || !created {
		t.Fatalf("SetOnce after expiry must succeed: %v %v", created, err)
	}

	// 5. Distributed Locker with Lua DelIfMatch
	unlock, ok, err := st.Acquire(ctx, "ord-99", 2*time.Second)
	if err != nil || !ok {
		t.Fatalf("first Acquire: %v %v", ok, err)
	}
	if _, ok2, err2 := st.Acquire(ctx, "ord-99", 2*time.Second); err2 != nil || ok2 {
		t.Fatalf("contested Acquire must fail: %v %v", ok2, err2)
	}
	unlock()
	unlock2, ok2, err2 := st.Acquire(ctx, "ord-99", 2*time.Second)
	if err2 != nil || !ok2 {
		t.Fatalf("re-Acquire after unlock failed: %v %v", ok2, err2)
	}
	unlock2()

	if err := st.Delete(ctx, rk); err != nil {
		t.Fatal(err)
	}
}
