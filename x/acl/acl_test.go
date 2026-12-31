package acl_test

import (
	"context"
	"testing"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/acl"
)

func TestRolesHierarchyOwnersAndGuards(t *testing.T) {
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Owner(1) })
	a := acl.New(tt.Bot, "mod", "admin")
	ctx := context.Background()
	_ = a.Grant(ctx, 2, "mod")
	_ = a.Grant(ctx, 3, "admin")

	tt.Bot.On().Cmd("warn").Guard(a.Guard("mod")).Do(func(c *gobale.Ctx) { c.Say("warned") })
	tt.Bot.On().Cmd("ban").Do(a.Require("admin", "فقط ادمین"), func(c *gobale.Ctx) { c.Say("banned") })

	tt.User(2).Says("/warn").Says("/ban") // mod: warn ok, ban refused
	tt.User(3).Says("/warn").Says("/ban")
	tt.User(1).Says("/ban")               // owner outranks every role
	tt.User(9).Says("/warn").Says("/ban") // no role
	tt.ExpectText(2, "warned")
	tt.ExpectText(2, "فقط ادمین")
	tt.ExpectText(3, "banned")
	tt.ExpectText(1, "banned")
	// the guest gets only the refusal of /ban; the /warn guard is silent
	if msgs := tt.Chat(9); len(msgs) != 1 || msgs[0].Text != "فقط ادمین" {
		t.Fatalf("guest chat: %v", msgs)
	}
}

func TestGrantRevokeCacheAndList(t *testing.T) {
	tt := gobaletest.New(t)
	a := acl.New(tt.Bot)
	ctx := context.Background()
	if a.Allowed(ctx, 5, "mod") {
		t.Fatal("no role yet")
	}
	_ = a.Grant(ctx, 5, "admin")
	if !a.Allowed(ctx, 5, "mod") || !a.Allowed(ctx, 5, "admin") || a.Role(ctx, 5) != "admin" {
		t.Fatal("grant must invalidate the cache immediately")
	}
	m, err := a.List(ctx)
	if err != nil || m[5] != "admin" {
		t.Fatalf("%v %v", m, err)
	}
	_ = a.Revoke(ctx, 5)
	if a.Allowed(ctx, 5, "mod") {
		t.Fatal("revoked")
	}
	if err := a.Grant(ctx, 5, "owner"); err == nil {
		t.Fatal("owner is not grantable")
	}
	if err := a.Grant(ctx, 5, "nope"); err == nil {
		t.Fatal("unknown role")
	}
	if a.Allowed(ctx, 5, "nope") {
		t.Fatal("unknown minimum role never allows")
	}
}
