package broadcast_test

import (
	"context"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/broadcast"
	"github.com/PHX-Go/GoBale/v2/x/outbox"
	"github.com/PHX-Go/GoBale/v2/x/users"
)

func seed(t *testing.T, tt *gobaletest.T, ids ...int64) *users.Registry {
	reg := users.New(tt.Bot)
	tt.Bot.On().Use(reg.Track())
	for _, id := range ids {
		tt.User(id).Says("hi")
	}
	return reg
}

func TestCampaignSendsMarksBlockedAndReports(t *testing.T) {
	tt := gobaletest.New(t)
	reg := seed(t, tt, 1, 2, 3, 4)
	tt.Reset()
	q := outbox.New().Rate(0).Start(context.Background())
	defer q.Stop(2 * time.Second)

	var progress []broadcast.Report
	var mu sync.Mutex
	b := broadcast.New(tt.Bot, q, reg).OnProgress(func(r broadcast.Report) { mu.Lock(); progress = append(progress, r); mu.Unlock() })
	// user 3 blocked the bot
	tt.Stub("sendMessage", `{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}}`)
	rep, err := b.Run(context.Background(), "promo1", func(s *gobale.SendChain) *gobale.SendChain { return s.Text("تخفیف!") })
	if err != nil || !rep.Done || rep.Total != 4 || rep.Sent != 4 {
		t.Fatalf("%+v %v", rep, err)
	}
	if len(tt.Calls("sendMessage")) != 4 {
		t.Fatalf("calls %d", len(tt.Calls("sendMessage")))
	}
	mu.Lock()
	if len(progress) == 0 || !progress[len(progress)-1].Done {
		t.Fatalf("final progress missing: %+v", progress)
	}
	mu.Unlock()

	// the same campaign id never sends twice
	rep2, _ := b.Run(context.Background(), "promo1", func(s *gobale.SendChain) *gobale.SendChain { return s.Text("تخفیف!") })
	if rep2.Total != 0 || rep2.Resumed != 4 || len(tt.Calls("sendMessage")) != 4 {
		t.Fatalf("%+v", rep2)
	}
	_ = b.Reset(context.Background(), "promo1")

	// a new campaign where everybody blocks the bot: all get marked
	tt.StubError("sendMessage", 403, "Forbidden: bot was blocked by the user")
	rep3, _ := b.Run(context.Background(), "promo2", func(s *gobale.SendChain) *gobale.SendChain { return s.Text("x") })
	if rep3.Blocked != 4 || rep3.Sent != 0 {
		t.Fatalf("%+v", rep3)
	}
	if ids, _ := reg.IDs(context.Background()); len(ids) != 0 {
		t.Fatalf("blocked users must leave the audience: %v", ids)
	}
}

func TestResumeAfterInterruption(t *testing.T) {
	tt := gobaletest.New(t)
	ids := []int64{}
	for i := int64(1); i <= 40; i++ {
		ids = append(ids, i)
	}
	reg := seed(t, tt, ids...)
	tt.Reset()
	q := outbox.New().Rate(200).Workers(1).Start(context.Background())
	defer q.Stop(2 * time.Second)
	b := broadcast.New(tt.Bot, q, reg)

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	rep, err := b.Run(ctx, "c1", func(s *gobale.SendChain) *gobale.SendChain { return s.Text("m") })
	if err == nil || rep.Done || rep.Sent == 0 || rep.Sent >= 40 {
		t.Fatalf("expected a partial run: %+v %v", rep, err)
	}
	first := len(tt.Calls("sendMessage"))
	time.Sleep(200 * time.Millisecond) // let queued leftovers of the cancelled run finish
	rep2, err := b.Run(context.Background(), "c1", func(s *gobale.SendChain) *gobale.SendChain { return s.Text("m") })
	if err != nil || !rep2.Done || rep2.Resumed == 0 {
		t.Fatalf("%+v %v", rep2, err)
	}
	covered := map[int64]bool{}
	for _, m := range tt.Sent() {
		covered[m.Chat] = true
	}
	if len(covered) != 40 {
		t.Fatalf("every user must receive the message at least once, got %d (first run sent %d)", len(covered), first)
	}
}
