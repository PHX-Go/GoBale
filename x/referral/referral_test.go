package referral_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale"
	"github.com/PHX-Go/GoBale/gobaletest"
	"github.com/PHX-Go/GoBale/x/referral"
)

func TestReferralDeepLinkDedupeAndStats(t *testing.T) {
	tt := gobaletest.New(t)
	var joins []string
	ref := referral.New(tt.Bot).OnJoin(func(c *gobale.Ctx, inviterID int64) {
		joins = append(joins, c.From().FirstName+"<-"+string(rune('0'+inviterID%10)))
		_, _ = tt.Bot.Send(inviterID).Text("کاربر جدید با لینک شما عضو شد!").Go()
	})
	welcome := func(c *gobale.Ctx) { _, _ = c.Say("خوش آمدید") }
	ref.Mount(welcome)
	tt.Bot.On().Cmd("start").Do(welcome)

	tt.User(20).Name("U20").Says("/start ref_10") // valid: 10 -> 20
	tt.User(30).Name("U30").Says("/start ref_10") // valid: 10 -> 30
	tt.User(40).Name("U40").Says("/start ref_20") // valid: 20 -> 40
	tt.User(20).Name("U20").Says("/start ref_30") // duplicate invitee: ignored
	tt.User(10).Name("U10").Says("/start ref_10") // self-referral: ignored
	tt.User(50).Name("U50").Says("/start ref_bad")
	tt.User(60).Name("U60").Says("/start")

	ctx := context.Background()
	if inv, err := ref.Inviter(ctx, 20); err != nil || inv != 10 {
		t.Fatalf("inviter(20) = %d, %v", inv, err)
	}
	if inv, _ := ref.Inviter(ctx, 10); inv != 0 {
		t.Fatalf("self-referral must be ignored, got %d", inv)
	}
	if st, err := ref.Stats(ctx, 10); err != nil || st.Count != 2 || st.LastAt.IsZero() {
		t.Fatalf("stats(10) = %+v, %v", st, err)
	}
	top, err := ref.Top(ctx, 5)
	if err != nil || len(top) != 2 || top[0].UserID != 10 || top[0].Count != 2 || top[1].UserID != 20 || top[1].Count != 1 {
		t.Fatalf("top = %+v, %v", top, err)
	}
	if len(joins) != 3 {
		t.Fatalf("expected 3 OnJoin calls, got %v", joins)
	}
	notifs := 0
	for _, m := range tt.Chat(10) {
		if strings.Contains(m.Text, "عضو شد") {
			notifs++
		}
	}
	if notifs != 2 {
		t.Fatalf("expected 2 referral notifications to user 10, got %d", notifs)
	}
	tt.ExpectText(50, "خوش آمدید")
	tt.ExpectText(60, "خوش آمدید")
	if link := ref.Link(10); !strings.HasSuffix(link, "/test_bot?start=ref_10") {
		t.Fatalf("unexpected link: %q", link)
	}
}

func TestCustomPrefixAndHandler(t *testing.T) {
	tt := gobaletest.New(t)
	ref := referral.New(tt.Bot).Prefix("inv_")
	tt.Bot.On().DeepLink("inv_*").Do(ref.Handler(func(c *gobale.Ctx) {
		_, _ = c.Say("invited:" + ref.Code(5))
	}))

	tt.User(9).Says("/start inv_5")
	tt.ExpectText(9, "invited:inv_5")
	if inv, _ := ref.Inviter(context.Background(), 9); inv != 5 {
		t.Fatalf("inv=%d", inv)
	}
}

type lockingStore struct {
	*gobale.MemoryStore
	mu        sync.Mutex
	seen      []string
	active    int
	failStats bool
}

func (l *lockingStore) Acquire(_ context.Context, key string, _ time.Duration) (func(), bool, error) {
	l.mu.Lock()
	l.seen = append(l.seen, key)
	l.active++
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.active--
			l.mu.Unlock()
		})
	}, true, nil
}

func (l *lockingStore) Load(ctx context.Context, key gobale.SessionKey) (*gobale.SessionData, error) {
	l.mu.Lock()
	fail := l.failStats && key.Chat == gobale.Namespace(8)
	l.mu.Unlock()
	if fail {
		return nil, errors.New("stats load failed")
	}
	return l.MemoryStore.Load(ctx, key)
}

func TestDistributedLockerAndStatsLoadError(t *testing.T) {
	ls := &lockingStore{MemoryStore: gobale.NewMemoryStore(0)}
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(ls) })
	ref := referral.New(tt.Bot)
	ctx := context.Background()

	if recorded, err := ref.Record(ctx, 20, 10); err != nil || !recorded {
		t.Fatalf("first record: recorded=%v err=%v", recorded, err)
	}
	ls.mu.Lock()
	joined := strings.Join(ls.seen, "|")
	active := ls.active
	ls.mu.Unlock()
	if active != 0 {
		t.Fatalf("leaked %d locks", active)
	}
	for _, want := range []string{"ref:invitee:20", "ref:inviter:10"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected lock %q in %q", want, joined)
		}
	}

	// transient statsNS read error must return an error instead of resetting count to 1
	ls.mu.Lock()
	ls.failStats = true
	ls.mu.Unlock()
	if _, err := ref.Record(ctx, 30, 10); err == nil {
		t.Fatal("expected error when stats load fails")
	}
	ls.mu.Lock()
	ls.failStats = false
	ls.mu.Unlock()
	if st, err := ref.Stats(ctx, 10); err != nil || st.Count != 1 {
		t.Fatalf("existing count must remain 1, got %+v err=%v", st, err)
	}
}
