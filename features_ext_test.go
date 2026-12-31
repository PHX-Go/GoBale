package gobale_test

import (
	"errors"
	"strings"
	"testing"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
)

func TestErrorReturningHandlers(t *testing.T) {
	var hooked []string
	tt := gobaletest.New(t, func(b *gobale.Builder) {
		b.ErrorReply("خطای داخلی").OnError(func(err error, c *gobale.Ctx) { hooked = append(hooked, err.Error()) })
	})
	tt.Bot.On().Cmd("pay").DoE(func(c *gobale.Ctx) error {
		if c.ArgInt(0) <= 0 {
			return gobale.UserErr("مبلغ نامعتبر است")
		}
		if c.ArgInt(0) > 100 {
			return errors.New("db down")
		}
		c.Say("پرداخت شد")
		return nil
	}, func(c *gobale.Ctx) error { c.Say("دومین handler"); return nil })
	tt.Bot.On().Cmd("wrap").Do(gobale.E(func(c *gobale.Ctx) error { return gobale.UserErrf("کد %d", 7) }))
	tt.Bot.On().Cmd("btn").Do(func(c *gobale.Ctx) { c.Say("x", "go", "go") })
	tt.Bot.On().Callback("go").DoE(func(c *gobale.Ctx) error { return gobale.UserErr("فقط ادمین") })

	u := tt.User(1).Says("/pay 0")
	tt.ExpectText(1, "مبلغ نامعتبر است")
	u.Says("/pay 500")
	tt.ExpectText(1, "خطای داخلی")
	if len(hooked) != 1 || hooked[0] != "db down" {
		t.Fatalf("OnError hook: %v", hooked)
	}
	tt.Reset()
	u.Says("/pay 5")
	tt.ExpectText(1, "پرداخت شد")
	tt.ExpectText(1, "دومین handler")
	tt.Reset()
	u.Says("/wrap")
	tt.ExpectText(1, "کد 7")
	tt.Reset()
	u.Says("/btn").Presses("go")
	if got := tt.Toasts(); len(got) != 1 || got[0] != "فقط ادمین" {
		t.Fatalf("a UserError on a button press must be an alert: %v", got)
	}
}

func TestOnHandlerErrorOverride(t *testing.T) {
	var seen error
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.OnHandlerError(func(c *gobale.Ctx, err error) { seen = err }) })
	tt.Bot.On().Cmd("x").DoE(func(c *gobale.Ctx) error { return gobale.UserErr("custom") })
	tt.User(1).Says("/x")
	tt.ExpectNothing(1)
	if seen == nil || seen.Error() != "custom" {
		t.Fatal(seen)
	}
}

func TestFilters(t *testing.T) {
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Owner(1) })
	var got []string
	tt.Bot.On().Photo().When(gobale.Group().And(gobale.Admin().Not())).Do(func(c *gobale.Ctx) { got = append(got, "del-photo") })
	tt.Bot.On().Msg().Do(func(c *gobale.Ctx) { got = append(got, "msg") })
	tt.Bot.On().Cmd("f").
		When(gobale.Any(gobale.Owner(), gobale.From(7))).
		Unless(gobale.Lang("en")).
		Do(func(c *gobale.Ctx) { got = append(got, "f:"+c.From().FullName()) })

	tt.Stub("getChatMember", `{"ok":true,"result":{"status":"member","user":{"id":5,"first_name":"x"}}}`)
	tt.User(5).InGroup(-9).SaysPhoto("p", "") // group member: filter passes
	tt.Stub("getChatMember", `{"ok":true,"result":{"status":"administrator","user":{"id":5,"first_name":"x"}}}`)
	tt.User(6).InGroup(-9).SaysPhoto("p", "") // admin: Not() fails, falls through to the Msg handler... Photo route guard aborts silently
	tt.User(1).Says("/f")                     // owner
	tt.User(7).Name("هفت").Says("/f")         // allowed id
	tt.User(8).Says("/f")                     // neither
	tt.User(1).Lang("en-US").Says("/f")       // english blocked by Unless
	want := "del-photo|f:User1|f:هفت"
	if strings.Join(got, "|") != want {
		t.Fatalf("\n got %v\nwant %s", got, want)
	}
}

func TestFilterHelpersAndIf(t *testing.T) {
	tt := gobaletest.New(t)
	var order []string
	tt.Bot.On().Use(gobale.If(gobale.Group(), func(c *gobale.Ctx) { order = append(order, "group-mw"); c.Next() }))
	tt.Bot.On().Msg().Do(func(c *gobale.Ctx) { order = append(order, "msg") })
	tt.User(1).Says("a")
	tt.User(2).InGroup(-3).Says("b")
	if strings.Join(order, "|") != "msg|group-mw|msg" {
		t.Fatal(order)
	}
	if !gobale.All()(nil) || gobale.Any()(nil) {
		t.Fatal("empty All is true, empty Any is false")
	}
}

type buy struct {
	ID    int
	Qty   uint8
	Name  string
	Gift  bool
	Price float64
}

func TestTypedCallbackData(t *testing.T) {
	d := gobale.NewData[buy]("buy")
	in := buy{ID: -42, Qty: 3, Name: "a:b%c", Gift: true, Price: 1.5}
	enc, err := d.Encode(in)
	if err != nil || len(enc) > 64 || !strings.HasPrefix(enc, "buy:-42:3:") {
		t.Fatalf("%q %v", enc, err)
	}
	out, err := d.Decode(enc)
	if err != nil || out != in {
		t.Fatalf("%+v %v", out, err)
	}
	for _, bad := range []string{"buy:1", "sell:1:2:x:1:1", "buy:x:3:n:1:1.5", "buy:1:300:n:1:1.5", "buy:1:3:n:2:1.5"} {
		if _, err := d.Decode(bad); !errors.Is(err, gobale.ErrBadData) {
			t.Fatalf("%q must fail: %v", bad, err)
		}
	}
	long := buy{Name: strings.Repeat("x", 80)}
	if _, err := d.Encode(long); !errors.Is(err, gobale.ErrCallbackDataTooLong) {
		t.Fatal(err)
	}
}

func TestTypedDataRoutingAndButtonErrors(t *testing.T) {
	tt := gobaletest.New(t)
	d := gobale.NewData[buy]("buy")
	var got buy
	tt.Bot.On().Callback(d.Pattern()).Do(d.Handle(func(c *gobale.Ctx, v buy) error {
		got = v
		if v.ID == 0 {
			return gobale.UserErr("شناسه لازم است")
		}
		return nil
	}))
	tt.Bot.On().Cmd("shop").Do(func(c *gobale.Ctx) {
		c.Reply().Text("m").Buttons(d.Btn("دو عدد", buy{ID: 7, Qty: 2, Name: "x"}), d.Btn("خالی", buy{})).Go()
	})
	tt.Bot.On().Cmd("long").Do(func(c *gobale.Ctx) {
		if _, err := c.Reply().Text("m").Buttons(d.Btn("بلند", buy{Name: strings.Repeat("y", 80)})).Go(); !errors.Is(err, gobale.ErrInvalidButton) || !errors.Is(err, gobale.ErrCallbackDataTooLong) {
			t.Errorf("want invalid button wrapping too-long data, got %v", err)
		}
	})
	u := tt.User(1).Says("/shop").PressesLabel("دو عدد")
	if got.ID != 7 || got.Qty != 2 || got.Name != "x" {
		t.Fatalf("%+v", got)
	}
	u.PressesLabel("خالی")
	if toasts := tt.Toasts(); len(toasts) != 1 || toasts[0] != "شناسه لازم است" {
		t.Fatalf("%v", toasts)
	}
	u.Says("/long")
}

func TestTypedDataMisuse(t *testing.T) {
	must := func(name string, fn func()) {
		defer func() {
			if recover() == nil {
				t.Errorf("%s must panic", name)
			}
		}()
		fn()
	}
	must("not a struct", func() { gobale.NewData[int]("x") })
	must("bad prefix", func() { gobale.NewData[buy]("a:b") })
	must("unsupported field", func() { gobale.NewData[struct{ L []int }]("x") })
	must("unexported", func() { gobale.NewData[struct{ a int }]("x") })
}
