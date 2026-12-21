package gobale

import (
	"strings"
	"testing"
)

func TestDefaultSeparatorIsTwelveHeavyMinus(t *testing.T) {
	_, b := newFake(t)
	if b.Sep() != "➖➖➖➖➖➖➖➖➖➖➖➖" || len([]rune(b.Sep())) != 12 {
		t.Fatalf("%q", b.Sep())
	}
}

func TestCustomSeparatorAndValidation(t *testing.T) {
	if b := New(testToken).Separator("─", 20).MustGo(); b.Sep() != strings.Repeat("─", 20) {
		t.Fatal(b.Sep())
	}
	if b := New(testToken).SeparatorText("•—•—•").MustGo(); b.Sep() != "•—•—•" {
		t.Fatal(b.Sep())
	}
	for name, bl := range map[string]*Builder{
		"empty unit": New(testToken).Separator("", 5),
		"zero count": New(testToken).Separator("-", 0),
		"too many":   New(testToken).Separator("-", 101),
		"blank text": New(testToken).SeparatorText("  "),
	} {
		if _, err := bl.Go(); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
	// a later valid call clears an earlier invalid one
	if _, err := New(testToken).Separator("", 5).Separator("=", 5).Go(); err != nil {
		t.Fatal(err)
	}
}

func TestSepPlaceholderExpandedInEverySend(t *testing.T) {
	f, _ := newFake(t)
	b := New(testToken).BaseURL(f.srv.URL).Separator("=", 3).MustGo()
	f.results["sendMessage"] = okMsg
	f.results["sendPhoto"] = okMsg
	f.results["editMessageText"] = okMsg
	f.results["editMessageCaption"] = okMsg

	_, _ = b.Send(1).Text("عنوان\n{sep}\nمتن").Go()
	if got := f.last("sendMessage").Body["text"]; got != "عنوان\n===\nمتن" {
		t.Fatalf("%v", got)
	}
	_, _ = b.Send(1).Photo("id").Caption("{sep} cap").Go()
	if got := f.last("sendPhoto").Body["caption"]; got != "=== cap" {
		t.Fatalf("%v", got)
	}
	_, _ = b.Edit(1, 2).Text("a {sep} b").Go()
	if got := f.last("editMessageText").Body["text"]; got != "a === b" {
		t.Fatalf("%v", got)
	}
	_, _ = b.Edit(1, 2).Caption("{sep}").Go()
	if got := f.last("editMessageCaption").Body["caption"]; got != "===" {
		t.Fatalf("%v", got)
	}
	msg := Text().Line("الف").Sep().Line("ب").Go()
	_, _ = b.Send(1).Text(msg).Go()
	if got := f.last("sendMessage").Body["text"]; got != "الف\n===\nب" {
		t.Fatalf("%v", got)
	}
	c := b.newCtx(msgUpdate(1, "x"))
	if c.Sep() != "===" {
		t.Fatal(c.Sep())
	}
}

func TestSeparatorAutoCanBeDisabled(t *testing.T) {
	f, _ := newFake(t)
	b := New(testToken).BaseURL(f.srv.URL).SeparatorAuto(false).MustGo()
	f.results["sendMessage"] = okMsg
	_, _ = b.Send(1).Text("{sep}").Go()
	if got := f.last("sendMessage").Body["text"]; got != "{sep}" {
		t.Fatalf("placeholder must stay literal: %v", got)
	}
	if b.Sep() == "" {
		t.Fatal("Sep() must still work")
	}
}

func TestSeparatorInI18n(t *testing.T) {
	f, _ := newFake(t)
	tr := NewI18n("fa").Add("fa", map[string]string{"card": "عنوان\n{sep}\n{name}"})
	b := New(testToken).BaseURL(f.srv.URL).Separator("-", 4).I18n(tr).MustGo()
	c := b.newCtx(msgUpdate(1, "x"))
	if got := c.T("card", "name", "علی"); got != "عنوان\n----\nعلی" {
		t.Fatalf("%q", got)
	}
}
