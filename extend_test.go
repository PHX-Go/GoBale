package gobale

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryStoreListAndReservedNamespace(t *testing.T) {
	s := NewMemoryStore(time.Millisecond)
	defer s.Close()
	ctx := context.Background()
	ns := Namespace(7)
	_ = s.Save(ctx, SessionKey{Chat: ns, User: 2}, &SessionData{State: "a"})
	_ = s.Save(ctx, SessionKey{Chat: ns, User: 1}, &SessionData{State: "b"})
	_ = s.Save(ctx, SessionKey{Chat: 1, User: 1}, &SessionData{State: "c"})
	ids, _ := s.List(ctx, ns)
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
		t.Fatalf("%v", ids)
	}
	if !IsReserved(ns) || IsReserved(5) || IsReserved(-5) {
		t.Fatal("IsReserved")
	}
}

func TestCircuitBreakerOpensAndRecovers(t *testing.T) {
	f, _ := newFake(t)
	f.results["getMe"] = `{"ok":false,"error_code":502,"description":"bad gateway"}`
	b := New(testToken).BaseURL(f.srv.URL).Retries(0).Quiet().CircuitBreaker(3, 80*time.Millisecond).MustGo()
	for i := 0; i < 3; i++ {
		if _, err := b.Me().Go(); err == nil || errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("call %d should reach the server: %v", i, err)
		}
	}
	before := f.count("getMe")
	if _, err := b.Me().Go(); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("breaker must be open: %v", err)
	}
	if f.count("getMe") != before {
		t.Fatal("no request may be sent while open")
	}
	time.Sleep(100 * time.Millisecond)
	f.results["getMe"] = `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"b"}}`
	if _, err := b.Me().Go(); err != nil {
		t.Fatalf("must recover after cooldown: %v", err)
	}
	// client errors never open the breaker
	f.results["getMe"] = `{"ok":false,"error_code":400,"description":"bad"}`
	for i := 0; i < 5; i++ {
		_, _ = b.Me().Go()
	}
	if _, err := b.Me().Go(); errors.Is(err, ErrCircuitOpen) {
		t.Fatal("4xx must not trip the breaker")
	}
}

type recObs struct {
	updates []string
	apis    []string
}

func (r *recObs) ObserveUpdate(kind string, _ time.Duration, panicked bool) {
	if panicked {
		kind += "!"
	}
	r.updates = append(r.updates, kind)
}
func (r *recObs) ObserveAPI(m string, _ time.Duration, err error) { r.apis = append(r.apis, m) }

func TestObserverAndStats(t *testing.T) {
	f, _ := newFake(t)
	f.results["sendMessage"] = okMsg
	o := &recObs{}
	b := New(testToken).BaseURL(f.srv.URL).Quiet().Observer(o).MustGo()
	b.On().Cmd("a").Do(func(c *Ctx) { _, _ = c.ReplyText("x") })
	b.On().Cmd("p").Do(func(c *Ctx) { panic("x") })
	b.Process(msgUpdate(1, "/a"))
	b.Process(msgUpdate(1, "/p"))
	if len(o.updates) != 2 || o.updates[0] != "text" || o.updates[1] != "text!" {
		t.Fatalf("%v", o.updates)
	}
	if len(o.apis) != 1 || o.apis[0] != "sendMessage" {
		t.Fatalf("%v", o.apis)
	}
	if st := b.Stats(); st.Workers != 32 || st.QueueCap != 4096 || st.Running != 0 {
		t.Fatalf("%+v", st)
	}
	if b.Store() == nil {
		t.Fatal("Store()")
	}
}
