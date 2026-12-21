package gobale

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func logBot(t *testing.T, level slog.Level, mod func(*Builder)) (*Bot, *bytes.Buffer, *fakeBale) {
	t.Helper()
	f, _ := newFake(t)
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level}))
	b := New(testToken).BaseURL(f.srv.URL).Logger(l)
	if mod != nil {
		mod(b)
	}
	return b.MustGo(), &buf, f
}

func TestCtxLogCarriesIdentifiersAndComponent(t *testing.T) {
	b, buf, _ := logBot(t, slog.LevelDebug, nil)
	b.On().Cmd("hi").Do(func(c *Ctx) { c.Log().Info("custom", "k", 1) })
	run(b, msgUpdate(7, "/hi"))
	out := buf.String()
	for _, want := range []string{"component=gobale", "update=1", "chat=7", "user=7", "cmd=hi", "msg=custom", "update received"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "gobale:") {
		t.Fatalf("manual prefix must be gone:\n%s", out)
	}
}

func TestAPICallDebugLogHasNoToken(t *testing.T) {
	b, buf, f := logBot(t, slog.LevelDebug, nil)
	f.results["sendMessage"] = okMsg
	_, _ = b.Send(1).Text("x").Go()
	out := buf.String()
	if !strings.Contains(out, `msg="api call"`) || !strings.Contains(out, "method=sendMessage") {
		t.Fatalf("api call log missing:\n%s", out)
	}
	if strings.Contains(out, "TESTTOKEN") {
		t.Fatal("token leaked into logs")
	}
}

func TestSlowHandlerWarning(t *testing.T) {
	b, buf, _ := logBot(t, slog.LevelInfo, func(bl *Builder) { bl.SlowHandler(10 * time.Millisecond) })
	b.On().Cmd("slow").Do(func(c *Ctx) { time.Sleep(30 * time.Millisecond) })
	run(b, msgUpdate(1, "/slow"))
	if !strings.Contains(buf.String(), `msg="slow handler"`) || !strings.Contains(buf.String(), "level=WARN") {
		t.Fatalf("no slow warning:\n%s", buf.String())
	}
}

func TestPanicLogUsesUpdateAttrs(t *testing.T) {
	b, buf, _ := logBot(t, slog.LevelInfo, nil)
	b.On().Cmd("boom").Do(func(c *Ctx) { panic("x") })
	run(b, msgUpdate(3, "/boom"))
	out := buf.String()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "chat=3") || !strings.Contains(out, "stack=") {
		t.Fatalf("%s", out)
	}
}

func TestRedactTokenHandler(t *testing.T) {
	var buf bytes.Buffer
	h := slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: redactToken(testToken)})
	l := slog.New(h)
	l.Info("x", "s", "url/bot"+testToken+"/m", "e", errors.New("fail "+testToken))
	if strings.Contains(buf.String(), "TESTTOKEN") || strings.Count(buf.String(), "<token>") != 2 {
		t.Fatal(buf.String())
	}
}

func TestQuietAndBuilderLoggerPrecedence(t *testing.T) {
	b := New(testToken).Quiet().MustGo()
	b.log.Error("nothing should be printed") // must not panic or print
	var buf bytes.Buffer
	custom := slog.New(slog.NewTextHandler(&buf, nil))
	b2 := New(testToken).Quiet().Logger(custom).MustGo()
	b2.log.Info("hello")
	if !strings.Contains(buf.String(), "hello") {
		t.Fatal("Logger() must win over Quiet()")
	}
}
