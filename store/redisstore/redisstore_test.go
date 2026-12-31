package redisstore

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// fakeRedis speaks just enough RESP for AUTH, SELECT, GET, SET (PX/NX), DEL, SCAN and EVAL
func fakeRedis(t *testing.T) (addr string, cmds *[]string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	data := map[string]string{}
	log := &[]string{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
					args := make([]string, n)
					for i := range args {
						l, _ := r.ReadString('\n')
						sz, _ := strconv.Atoi(strings.TrimSpace(l[1:]))
						buf := make([]byte, sz+2)
						_, _ = r.Read(buf[:0])
						read := 0
						for read < len(buf) {
							m, err := r.Read(buf[read:])
							if err != nil {
								return
							}
							read += m
						}
						args[i] = string(buf[:sz])
					}
					mu.Lock()
					*log = append(*log, strings.Join(args, " "))
					switch strings.ToUpper(args[0]) {
					case "AUTH", "SELECT":
						fmt.Fprint(c, "+OK\r\n")
					case "SET":
						hasNX := false
						for _, a := range args[3:] {
							if strings.ToUpper(a) == "NX" {
								hasNX = true
							}
						}
						if hasNX {
							if _, exists := data[args[1]]; exists {
								fmt.Fprint(c, "$-1\r\n")
								break
							}
						}
						data[args[1]] = args[2]
						fmt.Fprint(c, "+OK\r\n")
					case "DEL":
						delete(data, args[1])
						fmt.Fprint(c, ":1\r\n")
					case "EVAL":
						key, val := args[3], args[4]
						if cur, ok := data[key]; ok && cur == val {
							delete(data, key)
							fmt.Fprint(c, ":1\r\n")
						} else {
							fmt.Fprint(c, ":0\r\n")
						}
					case "SCAN":
						pat := strings.TrimSuffix(args[3], "*")
						var keys []string
						for k := range data {
							if strings.HasPrefix(k, pat) {
								keys = append(keys, k)
							}
						}
						fmt.Fprintf(c, "*2\r\n$1\r\n0\r\n*%d\r\n", len(keys))
						for _, k := range keys {
							fmt.Fprintf(c, "$%d\r\n%s\r\n", len(k), k)
						}
					case "GET":
						if v, ok := data[args[1]]; ok {
							fmt.Fprintf(c, "$%d\r\n%s\r\n", len(v), v)
						} else {
							fmt.Fprint(c, "$-1\r\n")
						}
					}
					mu.Unlock()
				}
			}()
		}
	}()
	return ln.Addr().String(), log
}

func TestRoundTripAndReconnect(t *testing.T) {
	addr, cmds := fakeRedis(t)
	conn := Dial(addr, Options{Password: "pw", DB: 2, IOTimeout: time.Second})
	defer conn.Close()
	st := New(conn, time.Hour)
	ctx := context.Background()
	key := gobale.SessionKey{Chat: 1, User: 2}

	if d, err := st.Load(ctx, key); err != nil || d != nil {
		t.Fatalf("missing key: %v %v", d, err)
	}
	if err := st.Save(ctx, key, &gobale.SessionData{State: "s", Data: map[string]any{"n": 3, "t": "سلام"}}); err != nil {
		t.Fatal(err)
	}
	d, err := st.Load(ctx, key)
	if err != nil || d == nil || d.State != "s" || d.Data["t"] != "سلام" {
		t.Fatalf("%+v %v", d, err)
	}
	// connection killed by server side: client must reconnect transparently
	conn.mu.Lock()
	conn.nc.Close()
	conn.mu.Unlock()
	if d, err := st.Load(ctx, key); err != nil || d == nil {
		t.Fatalf("reconnect failed: %v %v", d, err)
	}
	if err := st.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.Load(ctx, key); d != nil {
		t.Fatal("not deleted")
	}
	joined := strings.Join(*cmds, "|")
	if !strings.Contains(joined, "AUTH pw") || !strings.Contains(joined, "SELECT 2") || !strings.Contains(joined, "PX 3600000") {
		t.Fatalf("commands: %s", joined)
	}
}

func TestListViaScan(t *testing.T) {
	addr, _ := fakeRedis(t)
	conn := Dial(addr, Options{})
	defer conn.Close()
	st := New(conn, time.Hour)
	ctx := context.Background()
	ns := gobale.Namespace(2)
	for _, u := range []int64{9, 4} {
		_ = st.Save(ctx, gobale.SessionKey{Chat: ns, User: u}, &gobale.SessionData{State: "s"})
	}
	_ = st.Save(ctx, gobale.SessionKey{Chat: 5, User: 1}, &gobale.SessionData{State: "other"})
	_, _ = st.SetOnce(ctx, "tok", time.Minute)
	ids, err := st.List(ctx, ns)
	if err != nil || len(ids) != 2 || ids[0] != 4 || ids[1] != 9 {
		t.Fatalf("%v %v", ids, err)
	}
}

func TestDistributedOnceAndLock(t *testing.T) {
	addr, _ := fakeRedis(t)
	conn := Dial(addr, Options{})
	defer conn.Close()
	st := New(conn, time.Hour)
	ctx := context.Background()

	var _ gobale.OnceStore = st
	var _ gobale.Locker = st

	created, err := st.SetOnce(ctx, "cb:1", time.Minute)
	if err != nil || !created {
		t.Fatalf("first SetOnce: %v %v", created, err)
	}
	created, err = st.SetOnce(ctx, "cb:1", time.Minute)
	if err != nil || created {
		t.Fatalf("second SetOnce must be false: %v %v", created, err)
	}

	unlock, ok, err := st.Acquire(ctx, "order:42", time.Minute)
	if err != nil || !ok {
		t.Fatalf("first Acquire: %v %v", ok, err)
	}
	if _, ok2, err2 := st.Acquire(ctx, "order:42", time.Minute); err2 != nil || ok2 {
		t.Fatalf("concurrent Acquire must fail while locked: %v %v", ok2, err2)
	}
	unlock()
	unlock() // idempotent

	unlock2, ok2, err2 := st.Acquire(ctx, "order:42", time.Minute)
	if err2 != nil || !ok2 {
		t.Fatalf("Acquire after unlock must succeed: %v %v", ok2, err2)
	}
	unlock2()
}
