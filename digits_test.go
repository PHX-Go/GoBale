package gobale

import (
	"strings"
	"testing"
)

func TestTextAndRegexRoutesAcceptPersianDigits(t *testing.T) {
	_, b := newFake(t)
	var got []string
	b.On().Text("1").Do(func(c *Ctx) { got = append(got, "text1") })
	b.On().Regex(`^order (\d+)$`).Do(func(c *Ctx) { got = append(got, "order:"+c.ParamAt(0)) })
	b.On().Regex(`^کد ([۰-۹]+)$`).Do(func(c *Ctx) { got = append(got, "code:"+c.ParamAt(0)) })
	b.On().Msg().Do(func(c *Ctx) { got = append(got, "msg:"+c.Text()) })
	for _, in := range []string{"۱", "1", "order ۱۲", "order 12", "order ٣٤", "کد ۵۶", "سلام"} {
		run(b, msgUpdate(1, in))
	}
	want := "text1|text1|order:12|order:12|order:34|code:۵۶|msg:سلام"
	if strings.Join(got, "|") != want {
		t.Fatalf("\n got %s\nwant %s", strings.Join(got, "|"), want)
	}
}

func TestNormalizeDigitsOption(t *testing.T) {
	for _, on := range []bool{false, true} {
		f, _ := newFake(t)
		bl := New(testToken).BaseURL(f.srv.URL).Quiet()
		if on {
			bl.NormalizeDigits()
		}
		b := bl.MustGo()
		var text, arg0, flag, raw string
		var days int
		b.On().Cmd("cmd2").Flag("d", "days").Int().Do(func(c *Ctx) {
			arg0, days, flag = c.Arg(0), c.FlagInt("d"), c.FlagString("n")
		})
		b.On().Msg().Do(func(c *Ctx) { text = c.Text(); raw = c.Message.Text })
		run(b, msgUpdate(1, "/cmd۲ ۱۲۳ -d ۷"))
		run(b, msgUpdate(1, "شماره ۱۲۳"))
		if on {
			if arg0 != "123" || days != 7 || text != "شماره 123" || raw != "شماره ۱۲۳" {
				t.Fatalf("on: arg0=%q days=%d text=%q raw=%q", arg0, days, text, raw)
			}
		} else {
			// off: the command name "cmd۲" does not match "cmd2", so it is plain text, as before
			if arg0 != "" || text != "/cmd۲ ۱۲۳ -d ۷" && text != "شماره ۱۲۳" {
				t.Fatalf("off: arg0=%q text=%q", arg0, text)
			}
		}
		_ = flag
	}
}

func TestSessionNumbersAcceptPersianStrings(t *testing.T) {
	_, b := newFake(t)
	c := b.newCtx(msgUpdate(1, "x"))
	c.Session().Set("n", "۴۲")
	if c.Session().Int("n") != 42 {
		t.Fatal(c.Session().Int("n"))
	}
}
