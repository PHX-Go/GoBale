package gobale

import (
	"strings"
	"testing"
)

func TestOnlyRegisteredCommandsAreCommands(t *testing.T) {
	_, b := newFake(t)
	var got []string
	b.On().Cmd("start").Do(func(c *Ctx) { got = append(got, "start:"+c.Arg(0)) })
	b.On().State("name").Do(func(c *Ctx) { got = append(got, "state:"+c.Text()) })
	b.On().Msg().Do(func(c *Ctx) { got = append(got, "msg:"+c.Text()+":cmd="+c.Cmd()+":args="+strings.Join(c.Args(), ",")) })
	b.On().Cmd("setstate").Do(func(c *Ctx) { c.SetState("name") })

	run(b, msgUpdate(1, "/start x"))
	run(b, msgUpdate(1, "/nope a b"))    // unregistered: plain text, no command, no args
	run(b, msgUpdate(1, "/home/user/x")) // path, not a command
	run(b, msgUpdate(1, "/"))
	run(b, msgUpdate(1, "/setstate"))
	run(b, msgUpdate(1, "/typed-in-state")) // unregistered command text reaches the FSM like any text
	want := "start:x|msg:/nope a b:cmd=:args=|msg:/home/user/x:cmd=:args=|msg:/:cmd=:args=|state:/typed-in-state"
	if strings.Join(got, "|") != want {
		t.Fatalf("\n got %s\nwant %s", strings.Join(got, "|"), want)
	}
}

func TestUnknownRouteOnlyForLetterLeadingNames(t *testing.T) {
	_, b := newFake(t)
	var got []string
	b.On().Cmd("ok").Do(func(c *Ctx) { got = append(got, "ok") })
	b.On().Unknown().Do(func(c *Ctx) { got = append(got, "unknown:"+c.Cmd()+":"+c.Arg(0)) })
	b.On().Msg().Do(func(c *Ctx) { got = append(got, "msg:"+c.Text()) })
	run(b, msgUpdate(1, "/ok"))
	run(b, msgUpdate(1, "/wat now"))
	run(b, msgUpdate(1, "/123"))
	run(b, msgUpdate(1, "hello"))
	if strings.Join(got, "|") != "ok|unknown:wat:now|msg:/123|msg:hello" {
		t.Fatalf("%v", got)
	}
}

func TestCustomPrefixes(t *testing.T) {
	_, b := newFake(t)
	b2 := New(testToken).BaseURL(b.tr.base).Prefixes("/", ".").MustGo()
	var got []string
	b2.On().Cmd("stat").Do(func(c *Ctx) { got = append(got, "stat"+c.Prefix()) })
	b2.On().Cmd("only").Prefix(".").Do(func(c *Ctx) { got = append(got, "only") })
	b2.On().Msg().Do(func(c *Ctx) { got = append(got, "msg") })
	for _, txt := range []string{"/stat", ".stat", "!stat", "/only", ".only", "...wait", ".5"} {
		run(b2, msgUpdate(1, txt))
	}
	if strings.Join(got, "|") != "stat/|stat.|msg|msg|only|msg|msg" {
		t.Fatalf("%v", got)
	}
	if _, err := New(testToken).Prefixes("a").Go(); err == nil {
		t.Fatal("letters must be rejected as prefix")
	}
	if _, err := New(testToken).Prefixes("/", "/").Go(); err == nil {
		t.Fatal("duplicates must be rejected")
	}
}

func flagBot(t *testing.T, strict bool) (*Bot, *fakeBale, *[]string) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	var out []string
	r := b.On().Cmd("ban")
	if strict {
		r.StrictFlags()
	}
	r.Flag("d", "days").Int().Default(1).Help("روز").
		Flag("r", "reason").Str().
		Flag("s", "silent").Bool().
		Do(func(c *Ctx) {
			out = append(out, strings.Join([]string{
				"days=" + itoa(int64(c.FlagInt("days"))), "d=" + itoa(int64(c.FlagInt("d"))),
				"reason=" + c.FlagString("reason"), "silent=" + map[bool]string{true: "y", false: "n"}[c.FlagBool("s")],
				"has_d=" + map[bool]string{true: "y", false: "n"}[c.Has("d")],
				"args=" + strings.Join(c.Args(), ","),
			}, " "))
		})
	return b, f, &out
}

func TestDeclaredFlagsAreParsedUndeclaredStayArguments(t *testing.T) {
	b, _, out := flagBot(t, false)
	run(b, msgUpdate(1, `/ban 123 -d ۷ --reason="spam link" -s extra`))
	run(b, msgUpdate(1, `/ban 5 --days=3 --foo -x -5 --unknown=1`))
	run(b, msgUpdate(1, `/ban -- -d 9`))
	run(b, msgUpdate(1, `/ban`))
	want := []string{
		"days=7 d=7 reason=spam link silent=y has_d=y args=123,extra",
		"days=3 d=3 reason= silent=n has_d=y args=5,--foo,-x,-5,--unknown=1",
		"days=1 d=1 reason= silent=n has_d=n args=-d,9",
		"days=1 d=1 reason= silent=n has_d=n args=",
	}
	for i := range want {
		if (*out)[i] != want[i] {
			t.Fatalf("%d:\n got %s\nwant %s", i, (*out)[i], want[i])
		}
	}
}

func TestStrictFlagsRejectUnknown(t *testing.T) {
	b, f, out := flagBot(t, true)
	run(b, msgUpdate(1, "/ban 1 --nope"))
	if len(*out) != 0 {
		t.Fatal("handler must not run")
	}
	txt := f.last("sendMessage").Body["text"].(string)
	if !strings.Contains(txt, "--nope") || !strings.Contains(txt, "/ban [-d|--days عدد]") || !strings.Contains(txt, "روز") {
		t.Fatalf("usage reply: %s", txt)
	}
	run(b, msgUpdate(1, "/ban -5 10")) // numbers are never flags, even in strict mode
	if len(*out) != 1 {
		t.Fatal("negative numbers must stay arguments")
	}
}

func TestFlagValueErrorsAlwaysReported(t *testing.T) {
	b, f, out := flagBot(t, false)
	for _, txt := range []string{"/ban -d abc", "/ban -d", "/ban -d -r x", "/ban --silent=maybe"} {
		f.mu.Lock()
		n := len(f.calls)
		f.mu.Unlock()
		run(b, msgUpdate(1, txt))
		f.mu.Lock()
		grew := len(f.calls) > n
		f.mu.Unlock()
		if !grew {
			t.Fatalf("%q must reply with usage", txt)
		}
	}
	if len(*out) != 0 {
		t.Fatal("handler ran despite invalid flags")
	}
}

func TestRequiredFlagAndCustomErrorHandler(t *testing.T) {
	_, b := newFake(t)
	var msg string
	ran := false
	b.On().Cmd("pay").Flag("a", "amount").Int().Required().
		OnFlagError(func(c *Ctx, e *FlagError) { msg = e.Flag + "|" + e.Reason }).
		Do(func(c *Ctx) { ran = true })
	run(b, msgUpdate(1, "/pay"))
	if ran || msg != "-a|--amount|الزامی است" {
		t.Fatalf("ran=%v msg=%q", ran, msg)
	}
	run(b, msgUpdate(1, "/pay -a 5"))
	if !ran {
		t.Fatal("valid call must run")
	}
}

func TestFlagDeclarationMisusePanics(t *testing.T) {
	_, b := newFake(t)
	must := func(name string, fn func()) {
		defer func() {
			if recover() == nil {
				t.Fatalf("%s must panic", name)
			}
		}()
		fn()
	}
	must("flag on text route", func() { b.On().Text("x").Flag("a", "") })
	must("long too short", func() { b.On().Cmd("a").Flag("", "x") })
	must("short too long", func() { b.On().Cmd("b").Flag("ab", "") })
	must("duplicate", func() { b.On().Cmd("c").Flag("a", "").Flag("a", "") })
	must("bad default", func() { b.On().Cmd("d").Flag("n", "num").Int().Default("x") })
	must("bad cmd name", func() { b.On().Cmd("a b") })
}

func TestSplitArgsQuotes(t *testing.T) {
	got := splitArgs(`a "b c" 'd e' «f g» it's "" last`)
	want := []string{"a", "b c", "d e", "f g", "it's", "", "last"}
	if strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
		t.Fatalf("%q", got)
	}
}
