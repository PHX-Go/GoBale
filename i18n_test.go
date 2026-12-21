package gobale

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestI18nCatalogAndFallback(t *testing.T) {
	i := NewI18n("fa")
	if err := i.LoadJSON("fa", strings.NewReader(`{"hi":"سلام {name}","menu":{"back":"بازگشت"}}`)); err != nil {
		t.Fatal(err)
	}
	i.Add("en-US", map[string]string{"hi": "Hello {name}"})
	if got := i.T("en", "hi", "name", "Ali"); got != "Hello Ali" {
		t.Fatal(got)
	}
	if got := i.T("en", "menu.back"); got != "بازگشت" {
		t.Fatalf("fallback to default failed: %s", got)
	}
	if i.T("fa", "nope") != "nope" {
		t.Fatal("missing key must return key")
	}
}

func TestI18nLoadFS(t *testing.T) {
	fsys := fstest.MapFS{"lang/fa.json": {Data: []byte(`{"a":"الف"}`)}, "lang/en.json": {Data: []byte(`{"a":"A"}`)}}
	i := NewI18n("fa")
	if err := i.LoadFS(fsys, "lang"); err != nil || !i.Has("en") || !i.Has("fa") {
		t.Fatalf("%v", err)
	}
}

func TestCtxLangResolution(t *testing.T) {
	f, _ := newFake(t)
	_ = f
	i := NewI18n("fa").Add("fa", map[string]string{"hi": "سلام"}).Add("en", map[string]string{"hi": "Hello"})
	f2, _ := newFake(t)
	b := New(testToken).BaseURL(f2.srv.URL).I18n(i).MustGo()
	f2.results["sendMessage"] = okMsg
	var got []string
	b.On().Cmd("hi").Do(func(c *Ctx) { got = append(got, c.T("hi")) })
	b.On().Cmd("en").Do(func(c *Ctx) { c.SetLang("en") })

	u := msgUpdate(1, "/hi")
	u.Message.From.LanguageCode = "en-GB"
	run(b, u) // Bale language_code wins over default
	u2 := msgUpdate(2, "/hi")
	run(b, u2) // no language_code: default
	run(b, msgUpdate(3, "/en"))
	run(b, msgUpdate(3, "/hi")) // saved choice persists
	if strings.Join(got, ",") != "Hello,سلام,Hello" {
		t.Fatalf("%v", got)
	}
}
