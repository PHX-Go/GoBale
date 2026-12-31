package users_test

import (
	"context"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/users"
)

func TestTrackRegistersOnceAndTouchesRarely(t *testing.T) {
	tt := gobaletest.New(t)
	reg := users.New(tt.Bot).TouchEvery(time.Hour)
	tt.Bot.On().Use(reg.Track())
	tt.Bot.On().Msg().Do(func(c *gobale.Ctx) {})
	ctx := context.Background()

	tt.User(5).Name("علی").Lang("fa").Says("hi")
	u, err := reg.Get(ctx, 5)
	if err != nil || u == nil || u.Name != "علی" || u.Lang != "fa" || u.FirstSeen.IsZero() {
		t.Fatalf("%+v %v", u, err)
	}
	first := u.LastSeen
	time.Sleep(5 * time.Millisecond)
	tt.User(5).Name("علی").Lang("fa").Says("again")
	u2, _ := reg.Get(ctx, 5)
	if !u2.LastSeen.Equal(first) {
		t.Fatal("unchanged user must not be rewritten before TouchEvery")
	}
	tt.User(5).Name("علی رضا").Lang("fa").Says("renamed")
	if u3, _ := reg.Get(ctx, 5); u3.Name != "علی رضا" {
		t.Fatal("changed profile must be written immediately")
	}
	// groups are ignored by default
	tt.User(6).InGroup(-1).Says("x")
	if g, _ := reg.Get(ctx, 6); g != nil {
		t.Fatal("group-only users are not reachable and must not be registered")
	}
}

func TestBlockedFlagListingAndStats(t *testing.T) {
	tt := gobaletest.New(t)
	reg := users.New(tt.Bot)
	tt.Bot.On().Use(reg.Track())
	ctx := context.Background()
	for _, id := range []int64{3, 1, 2} {
		tt.User(id).Says("hi")
	}
	ids, err := reg.IDs(ctx)
	if err != nil || len(ids) != 3 || ids[0] != 1 || ids[2] != 3 {
		t.Fatalf("%v %v", ids, err)
	}
	_ = reg.MarkBlocked(ctx, 2, true)
	ids, _ = reg.IDs(ctx)
	if len(ids) != 2 || ids[1] != 3 {
		t.Fatalf("blocked must be excluded: %v", ids)
	}
	st, _ := reg.Stats(ctx)
	if st.Total != 3 || st.Blocked != 1 || st.Active24h != 2 {
		t.Fatalf("%+v", st)
	}
	// a blocked user who writes again is reachable again
	tt.User(2).Says("back")
	if u, _ := reg.Get(ctx, 2); u.Blocked {
		t.Fatal("blocked flag must clear when the user returns")
	}
}

type noList struct{ gobale.Store }

func TestNoListerError(t *testing.T) {
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(noList{gobale.NewMemoryStore(0)}) })
	reg := users.New(tt.Bot)
	if _, err := reg.IDs(context.Background()); err != users.ErrNoLister {
		t.Fatalf("%v", err)
	}
}
