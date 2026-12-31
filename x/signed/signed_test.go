package signed_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/signed"
)

func TestSignVerifyTamperUserAndExpiry(t *testing.T) {
	s := signed.New("secret")
	d := s.MustSign(7, "del", 42)
	if len(d) > 64 || !strings.HasPrefix(d, "del:42:") {
		t.Fatal(d)
	}
	parts, err := s.Verify(7, d)
	if err != nil || len(parts) != 2 || parts[1] != "42" {
		t.Fatalf("%v %v", parts, err)
	}
	if _, err := s.Verify(8, d); err != signed.ErrSig {
		t.Fatalf("another user must be rejected: %v", err)
	}
	if _, err := s.Verify(7, strings.Replace(d, "42", "43", 1)); err != signed.ErrSig {
		t.Fatalf("tamper: %v", err)
	}
	if _, err := signed.New("other").Verify(7, d); err != signed.ErrSig {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := s.Verify(7, "abc"); err != signed.ErrFormat {
		t.Fatalf("%v", err)
	}
	short := signed.New("k").TTL(time.Second)
	e := short.MustSign(1, "x")
	time.Sleep(1100 * time.Millisecond)
	if _, err := short.Verify(1, e); err != signed.ErrExpired {
		t.Fatalf("expiry: %v", err)
	}
	shared := signed.New("k").BindUser(false)
	if _, err := shared.Verify(99, shared.MustSign(1, "x")); err != nil {
		t.Fatalf("unbound data works for anyone: %v", err)
	}
	if _, err := s.Sign(1, "a:b"); err != signed.ErrBadParts {
		t.Fatal(err)
	}
	if _, err := s.Sign(1, strings.Repeat("x", 60)); err == nil || !strings.Contains(err.Error(), "64 bytes") {
		t.Fatal(err)
	}
}

func TestOnceAndRoute(t *testing.T) {
	tt := gobaletest.New(t)
	s := signed.New("k").Once()
	var got []string
	s.On(tt.Bot, "del", func(c *gobale.Ctx, args []string) { got = append(got, args[0]); c.Toast("حذف شد") })
	tt.Bot.On().Cmd("x").Do(func(c *gobale.Ctx) {
		c.Reply().Text("m").Buttons(gobale.Btn("حذف").Data(s.MustSign(c.UserID(), "del", 5))).Go()
	})
	u := tt.User(3).Says("/x")
	u.PressesLabel("حذف")
	u.PressesLabel("حذف") // replay
	if len(got) != 1 || got[0] != "5" {
		t.Fatalf("%v", got)
	}
	toasts := tt.Toasts()
	if len(toasts) != 2 || toasts[0] != "حذف شد" || !strings.Contains(toasts[1], "قبلاً استفاده") {
		t.Fatalf("%v", toasts)
	}
	// someone else pressing a copied button is refused
	tt.Reset()
	other := tt.User(4)
	data := s.MustSign(3, "del", 9)
	other.Sends(&gobale.Update{CallbackQuery: &gobale.CallbackQuery{ID: "2z", From: gobale.User{ID: 4}, Data: data, Message: &gobale.Message{MessageID: 1, Chat: gobale.Chat{ID: 4, Type: "private"}}}})
	if len(got) != 1 || len(tt.Toasts()) != 1 {
		t.Fatalf("%v %v", got, tt.Toasts())
	}
}

type memOnceStore struct {
	gobale.Store
	mu   sync.Mutex
	seen map[string]bool
}

func (m *memOnceStore) SetOnce(_ context.Context, key string, _ time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen[key] {
		return false, nil
	}
	m.seen[key] = true
	return true, nil
}

func TestDistributedOnceAcrossSigners(t *testing.T) {
	st := &memOnceStore{Store: gobale.NewMemoryStore(0), seen: map[string]bool{}}
	defer st.Store.(*gobale.MemoryStore).Close()

	s1 := signed.New("shared-secret").Once().Store(st)
	s2 := signed.New("shared-secret").Once().Store(st)

	data := s1.MustSign(11, "act", 77)
	if _, err := s1.Verify(11, data); err != nil {
		t.Fatalf("first verify failed: %v", err)
	}
	if _, err := s2.Verify(11, data); err != signed.ErrUsed {
		t.Fatalf("second server must reject reused token with ErrUsed, got %v", err)
	}

	// On() automatically uses bot.Store() when it implements OnceStore
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(st) })
	hits := 0
	s3 := signed.New("shared-secret").Once()
	s3.On(tt.Bot, "go", func(c *gobale.Ctx, args []string) { hits++ })
	tok := s3.MustSign(1, "go", 5)
	cb := func() *gobale.Update {
		return &gobale.Update{CallbackQuery: &gobale.CallbackQuery{
			ID: "2cb", From: gobale.User{ID: 1}, Data: tok,
			Message: &gobale.Message{MessageID: 1, Chat: gobale.Chat{ID: 1, Type: gobale.ChatPrivate}},
		}}
	}
	tt.User(1).Sends(cb()).Sends(cb())
	if hits != 1 {
		t.Fatalf("expected 1 hit with bot OnceStore, got %d", hits)
	}
}
