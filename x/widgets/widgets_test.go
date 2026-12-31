package widgets_test

import (
	"slices"
	"strings"
	"testing"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/fa"
	"github.com/PHX-Go/GoBale/v2/x/widgets"
)

func TestBars(t *testing.T) {
	if widgets.Bar(0.6, 10) != "▰▰▰▰▰▰▱▱▱▱" || widgets.Bar(2, 4) != "▰▰▰▰" || widgets.Bar(-1, 4) != "▱▱▱▱" {
		t.Fatal("bar")
	}
	if widgets.Percent(0.5, 4) != "▰▰▱▱ ۵۰٪" {
		t.Fatal(widgets.Percent(0.5, 4))
	}
}

func TestCalendarNavigateAndPick(t *testing.T) {
	tt := gobaletest.New(t)
	var got fa.Date
	cal := widgets.Calendar("d").OnPick(func(c *gobale.Ctx, d fa.Date) { got = d; c.Show("انتخاب: " + d.Persian()) }).Mount(tt.Bot)
	tt.Bot.On().Cmd("cal").Do(func(c *gobale.Ctx) { cal.Show(c, 1405, 9) })

	u := tt.User(1).Says("/cal")
	m := tt.Last(1)
	// Azar 1405 starts on Sunday: weekday row is disabled, first week has one blank before day 1
	if !m.HasButton("cal.d.pick:1405:9:16") || !m.HasButton("cal.d.nav:1405:10") || !m.HasButton("cal.d.nav:1405:8") {
		t.Fatalf("buttons: %v", m.ButtonData())
	}
	if len(m.Buttons) != 2+5 {
		t.Fatalf("rows %d", len(m.Buttons))
	}
	if m.Buttons[2][0].Disabled != true || m.Buttons[2][1].Data != "cal.d.pick:1405:9:1" {
		t.Fatalf("first week %v", m.Buttons[2])
	}
	u.Presses("cal.d.nav:1405:10")
	if !tt.Last(1).HasButton("cal.d.pick:1405:10:30") || tt.Last(1).HasButton("cal.d.pick:1405:10:31") {
		t.Fatal("Dey has 30 days")
	}
	u.Presses("cal.d.pick:1405:10:12")
	if got != (fa.Date{Year: 1405, Month: 10, Day: 12}) || !strings.Contains(tt.LastText(1), "۱۲ دی ۱۴۰۵") {
		t.Fatalf("%v %q", got, tt.LastText(1))
	}
}

func TestCalendarYearBounds(t *testing.T) {
	tt := gobaletest.New(t)
	cal := widgets.Calendar("d").Years(1405, 1405).Mount(tt.Bot)
	tt.Bot.On().Cmd("c").Do(func(c *gobale.Ctx) { cal.Show(c, 1405, 1) })
	tt.User(1).Says("/c")
	if tt.Last(1).HasButton("cal.d.nav:1404:12") {
		t.Fatal("must not navigate below the minimum year")
	}
	if !tt.Last(1).Buttons[0][0].Disabled {
		t.Fatal("previous must be a disabled placeholder")
	}
}

func TestNumpadFlow(t *testing.T) {
	tt := gobaletest.New(t)
	var done string
	np := widgets.Numpad("pin").MaxLen(4).Mask().OnDone(func(c *gobale.Ctx, v string) { done = v; c.Show("کد " + v) }).Mount(tt.Bot)
	tt.Bot.On().Cmd("pin").Do(func(c *gobale.Ctx) { np.Show(c) })
	u := tt.User(1).Says("/pin")
	u.Presses("np.pin:_:1").Presses("np.pin:1:2").Presses("np.pin:12:3")
	if !strings.Contains(tt.LastText(1), "●●●") {
		t.Fatalf("%q", tt.LastText(1))
	}
	u.Presses("np.pin:123:b").Presses("np.pin:12:9").Presses("np.pin:129:8").Presses("np.pin:1298:7") // fifth digit ignored
	if !strings.Contains(tt.LastText(1), "●●●●") {
		t.Fatalf("%q", tt.LastText(1))
	}
	u.Presses("np.pin:1298:ok")
	if done != "1298" {
		t.Fatalf("done=%q", done)
	}
}

func TestStars(t *testing.T) {
	tt := gobaletest.New(t)
	var got int
	st := widgets.Stars("r").Max(5).OnRate(func(c *gobale.Ctx, n int) { got = n }).Mount(tt.Bot)
	tt.Bot.On().Cmd("rate").Do(func(c *gobale.Ctx) { c.Reply().Text("امتیاز؟").Buttons(st.Row(0)...).Go() })
	tt.User(1).Says("/rate").Presses("st.r:4")
	if got != 4 {
		t.Fatal(got)
	}
	if row := st.Row(3); len(row) != 5 {
		t.Fatal(len(row))
	}
}

func TestMultiSelect(t *testing.T) {
	tt := gobaletest.New(t)
	var changes [][]string
	var done []string
	ms := widgets.MultiSelect("cats", "غذا|food", "نوشیدنی|drink", "دسر|dessert").
		Cols(2).
		Min(2).
		OnChange(func(c *gobale.Ctx, sel []string) { changes = append(changes, sel) }).
		OnDone(func(c *gobale.Ctx, sel []string) { done = sel }).
		Mount(tt.Bot)
	tt.Bot.On().Cmd("cats").Do(func(c *gobale.Ctx) { ms.Show(c, "drink") })

	u := tt.User(1).Says("/cats")
	m := tt.Last(1)
	if m.Buttons[0][1].Text != "☑ نوشیدنی" || m.Buttons[0][0].Text != "☐ غذا" {
		t.Fatalf("initial labels: %+v", m.Buttons)
	}
	u.PressesLabel("☐ غذا").PressesLabel("☑ نوشیدنی")
	u.PressesLabel("✔ تأیید") // only 1 selected, blocked by Min(2)
	if done != nil || len(tt.Toasts()) != 1 || !strings.Contains(tt.Toasts()[0], "۲") {
		t.Fatalf("min check failed: done=%v toasts=%v", done, tt.Toasts())
	}
	u.PressesLabel("☐ دسر").PressesLabel("✔ تأیید")
	if !slices.Equal(done, []string{"food", "dessert"}) {
		t.Fatalf("done=%v", done)
	}
	if len(changes) != 3 {
		t.Fatalf("changes=%v", changes)
	}
}
