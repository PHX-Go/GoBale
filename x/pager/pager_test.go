package pager_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/pager"
)

func items(n int) []pager.Item {
	var out []pager.Item
	for i := 1; i <= n; i++ {
		out = append(out, pager.Item{Label: fmt.Sprintf("کالا %d", i), Data: fmt.Sprintf("item:%d", i)})
	}
	return out
}

func TestPagingNavigationAndSelection(t *testing.T) {
	tt := gobaletest.New(t)
	p := pager.New("shop", pager.FromSlice(items(12))).PageSize(5).Cols(2).Footer(gobale.Btn("خانه").Data("home")).Mount(tt.Bot)
	tt.Bot.On().Cmd("shop").Do(func(c *gobale.Ctx) { p.Show(c) })
	var picked string
	tt.Bot.On().Callback("item:{n}").Do(func(c *gobale.Ctx) { picked = c.Param("n") })

	u := tt.User(1).Says("/shop")
	m := tt.Last(1)
	if !strings.Contains(m.Text, "صفحه ۱ از ۳") || !m.HasButton("item:5") || m.HasButton("item:6") || !m.HasButton("pg.shop:2") || m.HasButton("pg.shop:0") {
		t.Fatalf("%s %v", m.Text, m.ButtonData())
	}
	if len(m.Buttons[0]) != 2 {
		t.Fatalf("cols: %v", m.Buttons[0])
	}
	u.Presses("pg.shop:2").Presses("pg.shop:3")
	m = tt.Last(1)
	if len(tt.Chat(1)) != 1 || !m.HasButton("item:12") || m.HasButton("item:5") || m.HasButton("pg.shop:4") || !m.HasButton("pg.shop:2") || !m.HasButton("home") {
		t.Fatalf("%v", m.ButtonData())
	}
	u.Presses("item:11")
	if picked != "11" {
		t.Fatal(picked)
	}
}

func TestEmptyShrinkAndSourceError(t *testing.T) {
	tt := gobaletest.New(t)
	list := items(7)
	p := pager.New("l", func(_ context.Context, off, lim int) ([]pager.Item, int, error) {
		return pager.FromSlice(list)(nil, off, lim)
	}).PageSize(3).Mount(tt.Bot)
	tt.Bot.On().Cmd("l").Do(func(c *gobale.Ctx) { p.ShowPage(c, 3) })
	u := tt.User(1).Says("/l")
	if !tt.Last(1).HasButton("item:7") {
		t.Fatal("page 3 shows the last item")
	}
	list = list[:2] // the list shrank after the page was rendered
	u.Presses("pg.l:2")
	if !tt.Last(1).HasButton("item:2") || tt.Last(1).HasButton("pg.l:2") {
		t.Fatalf("clamped page: %v", tt.Last(1).ButtonData())
	}
	list = nil
	u.Says("/l")
	tt.ExpectText(1, "موردی برای نمایش نیست")
}
