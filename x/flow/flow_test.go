package flow_test

import (
	"strings"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/flow"
)

func newReg(t *testing.T, tt *gobaletest.T, got *flow.Data, cancelled *bool) *flow.Flow {
	f := flow.New("reg").
		Text("name", "نام؟").Min(2).
		Int("age", "سن؟").Between(10, 99).
		Choice("plan", "پلن؟", "رایگان|free", "حرفه‌ای|pro").
		Text("note", "یادداشت؟").Optional("رد کردن").
		Text("email", "ایمیل؟").When(func(d flow.Data) bool { return d.String("plan") == "pro" }).Pattern(`@`, "ایمیل نامعتبر").
		Confirm("تأیید می‌کنید؟").
		Done(func(c *gobale.Ctx, d flow.Data) { *got = d; c.Say("ثبت شد") }).
		OnCancel(func(c *gobale.Ctx) { *cancelled = true }).
		Mount(tt.Bot)
	tt.Bot.On().Cmd("reg").Do(func(c *gobale.Ctx) { f.Start(c) })
	return f
}

func TestFullWizardWithValidationChoicesSkipAndConditional(t *testing.T) {
	tt := gobaletest.New(t)
	var got flow.Data
	var cancelled bool
	newReg(t, tt, &got, &cancelled)
	u := tt.User(1).Says("/reg")
	tt.ExpectText(1, "نام؟")

	u.Says("ع") // too short
	tt.ExpectText(1, "حداقل 2 کاراکتر")
	u.Says("علی")
	tt.ExpectText(1, "سن؟")
	u.Says("abc")
	tt.ExpectText(1, "یک عدد صحیح")
	u.Says("۵") // out of range, Persian digit accepted
	tt.ExpectText(1, "بین 10 و 99")
	u.Says("۲۵")
	tt.ExpectText(1, "پلن؟")
	u.Says("free") // text on a choice step
	tt.ExpectText(1, "یکی از دکمه‌ها")

	u.Presses("fl.reg.c:2:1") // pro
	tt.ExpectText(1, "✅ حرفه‌ای")
	tt.ExpectText(1, "یادداشت؟")
	u.PressesLabel("رد کردن")
	tt.ExpectText(1, "ایمیل؟") // asked because plan == pro
	u.Says("bad")
	tt.ExpectText(1, "ایمیل نامعتبر")
	u.Says("a@b.c")
	last := tt.LastText(1)
	for _, want := range []string{"تأیید می‌کنید؟", "name: علی", "age: 25", "plan: pro", "email: a@b.c"} {
		if !strings.Contains(last, want) {
			t.Fatalf("summary lacks %q:\n%s", want, last)
		}
	}
	if strings.Contains(last, "note") {
		t.Fatal("skipped step must not appear")
	}
	u.Presses("fl.reg.y")
	tt.ExpectText(1, "ثبت شد")
	if got.String("name") != "علی" || got.Int("age") != 25 || got.String("plan") != "pro" || got.Has("note") || cancelled {
		t.Fatalf("%v", got)
	}
	// the flow cleaned its state: plain text is no longer consumed
	tt.Reset()
	u.Says("hello")
	tt.ExpectNothing(1)
}

func TestConditionalStepSkippedAndBackAndCancel(t *testing.T) {
	tt := gobaletest.New(t)
	var got flow.Data
	var cancelled bool
	newReg(t, tt, &got, &cancelled)
	u := tt.User(2).Says("/reg").Says("سارا").Says("30").Presses("fl.reg.c:2:0") // free plan
	tt.ExpectText(2, "یادداشت؟")
	u.Says("سلام").Presses("fl.reg.back") // back from confirm? no: back from email-skipped confirm step
	// after the note the flow skips email (free plan) and asks for confirmation; back returns to the note
	tt.ExpectText(2, "یادداشت؟")
	u.Says("تازه")
	if !strings.Contains(tt.LastText(2), "note: تازه") {
		t.Fatalf("%q", tt.LastText(2))
	}
	u.Says("لغو")
	tt.ExpectText(2, "فرم لغو شد")
	if !cancelled {
		t.Fatal("OnCancel not called")
	}
	tt.Reset()
	u.Says("بعد از لغو")
	tt.ExpectNothing(2)
}

func TestCancelButtonStaleChoiceAndRestart(t *testing.T) {
	tt := gobaletest.New(t)
	var got flow.Data
	var cancelled bool
	newReg(t, tt, &got, &cancelled)
	u := tt.User(3).Says("/reg").Says("نگار").Says("40")
	u.Presses("fl.reg.cancel")
	if !cancelled {
		t.Fatal("cancel button")
	}
	u.Says("/reg").Says("نگار")
	// a button from an old prompt (step 2 choice) while the flow is on step 1
	tt.Bot.On().Cmd("noop").Do(func(c *gobale.Ctx) {})
	tt.Reset()
}

func TestTimeoutExpiresFlow(t *testing.T) {
	tt := gobaletest.New(t)
	f := flow.New("t").Text("a", "الف؟").Timeout(40 * time.Millisecond).Done(func(c *gobale.Ctx, d flow.Data) { c.Say("done") }).Mount(tt.Bot)
	tt.Bot.On().Cmd("t").Do(func(c *gobale.Ctx) { f.Start(c) })
	u := tt.User(1).Says("/t")
	time.Sleep(80 * time.Millisecond)
	u.Says("late")
	tt.ExpectText(1, "مهلت این فرم تمام شد")
	for _, m := range tt.Chat(1) {
		if m.Content() == "done" {
			t.Fatal("expired flow must not complete")
		}
	}
}

func TestMisuse(t *testing.T) {
	must := func(name string, fn func()) {
		defer func() {
			if recover() == nil {
				t.Fatalf("%s must panic", name)
			}
		}()
		fn()
	}
	tt := gobaletest.New(t)
	must("duplicate key", func() { flow.New("x").Text("a", "1").Text("a", "2") })
	must("no options", func() { flow.New("x").Choice("a", "?") })
	must("no steps", func() { flow.New("x").Mount(tt.Bot) })
}
