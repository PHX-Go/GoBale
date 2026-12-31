package gobaletest_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
)

func TestConversationButtonsEditAndToast(t *testing.T) {
	tt := gobaletest.New(t)
	tt.Bot.On().Cmd("start").Do(func(c *gobale.Ctx) {
		c.Show("خانه", gobale.Row{"خرید", "buy:1"})
	})
	tt.Bot.On().Callback("buy:{id}").Do(func(c *gobale.Ctx) {
		c.Toast("ثبت شد " + c.Param("id"))
		c.Show("سبد: " + c.Param("id"))
	})
	tt.User(7).Says("/start").Presses("buy:1")
	tt.ExpectText(7, "سبد: 1")
	if got := tt.Toasts(); len(got) != 1 || got[0] != "ثبت شد 1" {
		t.Fatalf("%v", got)
	}
	if !tt.Last(7).Edited || len(tt.Chat(7)) != 1 {
		t.Fatal("button press must edit the same message")
	}
}

func TestGroupLangPhotoContactAndPayments(t *testing.T) {
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Owner(1) })
	tt.Bot.On().Photo().Do(func(c *gobale.Ctx) { c.Reply().Textf("photo:%s", c.Message.Caption).Go() })
	tt.Bot.On().Contact().Do(func(c *gobale.Ctx) {
		if p, ok := c.VerifiedPhone(); ok {
			c.Reply().Text("phone " + p).Go()
		}
	})
	tt.Bot.On().Cmd("who").Do(func(c *gobale.Ctx) {
		c.Reply().Text(c.From().LanguageCode + "|" + string(rune('0'+boolInt(c.IsGroup())))).Go()
	})
	tt.Bot.On().PreCheckout().Do(func(c *gobale.Ctx) { c.PreCheckout().OK().Go() })
	tt.Bot.On().Payment().Do(func(c *gobale.Ctx) { c.Reply().Text("paid " + c.Message.SuccessfulPayment.InvoicePayload).Go() })

	u := tt.User(5)
	u.SaysPhoto("f1", "cap").SharesContact("989121112233").Lang("fa").InGroup(-9).Says("/who")
	tt.ExpectText(5, "photo:cap")
	tt.ExpectText(5, "phone 989121112233")
	tt.ExpectText(-9, "fa|1")
	u.Pays("order:9", 5000)
	tt.ExpectText(5, "paid order:9")
	if c := tt.Calls("answerPreCheckoutQuery"); len(c) != 1 || c[0].Params["ok"] != true {
		t.Fatalf("%v", c)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestStubsErrorsAndMiniApp(t *testing.T) {
	tt := gobaletest.New(t)
	tt.StubError("sendMessage", 403, "Forbidden: bot was blocked")
	tt.Bot.On().Cmd("x").Do(func(c *gobale.Ctx) {
		if _, err := c.ReplyText("hi"); !gobale.IsForbidden(err) {
			t.Errorf("want forbidden, got %v", err)
		}
	})
	tt.User(1).Says("/x")
	d, err := tt.Bot.MiniApp().Verify(tt.InitData(gobale.WebAppUser{ID: 9, FirstName: "A"})).Go()
	if err != nil || d.User.ID != 9 {
		t.Fatalf("%v %+v", err, d)
	}
	old := gobaletest.SignInitData(gobaletest.Token, gobale.WebAppUser{ID: 9}, time.Now().Add(-48*time.Hour))
	if _, err := tt.Bot.MiniApp().Verify(old).Go(); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("%v", err)
	}
}

func TestPressMissingButtonFailsHelpfully(t *testing.T) {
	ft := &fakeTB{TB: t}
	tt := gobaletest.New(ft)
	tt.Bot.On().Cmd("s").Do(func(c *gobale.Ctx) { c.Say("x", "a", "a1") })
	tt.User(1).Says("/s")
	func() {
		defer func() { _ = recover() }()
		tt.User(1).Presses("nope")
	}()
	if !strings.Contains(ft.msg, "available data: [a1]") {
		t.Fatalf("message: %q", ft.msg)
	}
}

func TestReplyMenuAndSafirServer(t *testing.T) {
	tt := gobaletest.New(t)
	tt.Bot.On().Cmd("menu").Do(func(c *gobale.Ctx) {
		c.Reply().Text("منو").ReplyMenu("🛒 خرید", "📞 تماس").Go()
	})
	tt.Bot.On().Text("🛒 خرید").Do(func(c *gobale.Ctx) {
		c.Reply().Text("بسته شد").RemoveMenu().Go()
	})
	u := tt.User(1).Says("/menu")
	if !tt.Last(1).HasReplyButton("🛒 خرید") {
		t.Fatal("reply button missing")
	}
	u.TapsMenu("🛒 خرید")
	tt.ExpectText(1, "بسته شد")
	if !tt.Last(1).MenuRemoved {
		t.Fatal("expected MenuRemoved")
	}

	sf := gobaletest.NewSafir(t, 42)
	fid, err := sf.Safir.Upload(gobale.FileBytes("a.txt", []byte("hi")))
	if err != nil || fid == "" {
		t.Fatalf("upload: %v %q", err, fid)
	}
	if _, err := sf.Safir.To("09123456789").Text("hello").File(fid).Go(); err != nil {
		t.Fatal(err)
	}
	last := sf.Last()
	if last.Phone != "989123456789" || last.BotID != 42 || last.FileID != fid || last.Text != "hello" {
		t.Fatalf("unexpected safir call: %+v", last)
	}
	sf.StubError("09120000000", gobale.SafirNotBaleUser, "NotBaleUser")
	if _, err := sf.Safir.To("09120000000").OTP("1234").Go(); !gobale.IsSafirCode(err, gobale.SafirNotBaleUser) {
		t.Fatalf("want NotBaleUser, got %v", err)
	}
}

type fakeTB struct {
	testing.TB
	msg string
}

func (f *fakeTB) Fatalf(format string, a ...any) {
	f.msg = strings.TrimSpace(sprintf(format, a...))
	panic("fatal")
}
func (f *fakeTB) Helper() {}

func sprintf(f string, a ...any) string { return fmtSprintf(f, a...) }

var fmtSprintf = fmt.Sprintf
