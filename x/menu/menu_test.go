package menu_test

import (
	"testing"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/menu"
)

func TestNavigationStack(t *testing.T) {
	tt := gobaletest.New(t)
	m := menu.New("main").
		Page("home", func(c *gobale.Ctx, v *menu.View) { v.Text("خانه").Go("تنظیمات", "settings") }).
		Page("settings", func(c *gobale.Ctx, v *menu.View) { v.Text("تنظیمات").Go("زبان", "lang") }).
		Page("lang", func(c *gobale.Ctx, v *menu.View) { v.Text("زبان").Row("فارسی", "set:fa") }).
		Mount(tt.Bot)
	tt.Bot.On().Cmd("menu").Do(func(c *gobale.Ctx) { m.Open(c, "home") })

	u := tt.User(1).Says("/menu")
	if tt.Last(1).HasButton("mn.main.back") {
		t.Fatal("root page has no back button")
	}
	u.Presses("mn.main.go:settings")
	if tt.LastText(1) != "تنظیمات" || !tt.Last(1).HasButton("mn.main.back") || len(tt.Chat(1)) != 1 {
		t.Fatalf("%q %v", tt.LastText(1), tt.Last(1).ButtonData())
	}
	u.Presses("mn.main.go:lang").Presses("mn.main.back")
	if tt.LastText(1) != "تنظیمات" {
		t.Fatalf("back returns to the previous page: %q", tt.LastText(1))
	}
	u.Presses("mn.main.back")
	if tt.LastText(1) != "خانه" || tt.Last(1).HasButton("mn.main.back") {
		t.Fatal("back to root")
	}
	// reopening resets the stack
	u.Presses("mn.main.go:settings").Says("/menu")
	if tt.LastText(1) != "خانه" {
		t.Fatal("Open must reset")
	}
}
