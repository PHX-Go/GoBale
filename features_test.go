package gobale

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecordAndReplayReproducesTraffic(t *testing.T) {
	f1, _ := newFake(t)
	var buf bytes.Buffer
	rec := NewRecorder(&buf).Redact(func(u *Update) {
		if u.Message != nil {
			u.Message.Text = strings.ReplaceAll(u.Message.Text, "secret", "***")
		}
	})
	b1 := New(testToken).BaseURL(f1.srv.URL).Quiet().Recorder(rec).MustGo()
	var seen1 []string
	b1.On().Msg().Do(func(c *Ctx) { seen1 = append(seen1, c.Text()) })
	for i, txt := range []string{"hello", "my secret code", "/x unknown"} {
		u := msgUpdate(int64(i+1), txt)
		u.UpdateID = int64(i + 1)
		b1.Process(u)
	}
	if rec.Count() != 3 || strings.Count(buf.String(), "\n") != 3 {
		t.Fatalf("recorded %d lines: %q", rec.Count(), buf.String())
	}
	if seen1[1] != "my secret code" {
		t.Fatal("redaction must not touch the live update")
	}
	if strings.Contains(buf.String(), "secret") || !strings.Contains(buf.String(), "***") {
		t.Fatalf("recording must be scrubbed: %s", buf.String())
	}

	// a fresh bot replays the same traffic in order, and does not record it again
	f2, _ := newFake(t)
	var buf2 bytes.Buffer
	b2 := New(testToken).BaseURL(f2.srv.URL).Quiet().Recorder(NewRecorder(&buf2)).MustGo()
	var seen2 []string
	b2.On().Msg().Do(func(c *Ctx) { seen2 = append(seen2, c.Text()) })
	n, err := b2.Replay(&buf)
	if err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	if strings.Join(seen2, "|") != "hello|my *** code|/x unknown" || buf2.Len() != 0 {
		t.Fatalf("%v recorded-again=%d", seen2, buf2.Len())
	}
}

func TestReplayErrorsAndFileRecorder(t *testing.T) {
	f, b := newFake(t)
	_ = f
	if _, err := b.Replay(strings.NewReader("{\"t\":1,\"u\":{\"update_id\":1}}\nnot json\n")); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("%v", err)
	}
	path := filepath.Join(t.TempDir(), "rec.jsonl")
	rec, err := NewFileRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	b2 := New(testToken).BaseURL(f.srv.URL).Quiet().Recorder(rec).MustGo()
	b2.Process(msgUpdate(1, "one"))
	b2.shutdown(nil) // closes the recorder
	if st, err := os.Stat(path); err != nil || st.Size() == 0 || st.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Fatalf("%v %v", st, err)
	}
	var got []string
	b3 := New(testToken).BaseURL(f.srv.URL).Quiet().MustGo()
	b3.On().Msg().Do(func(c *Ctx) { got = append(got, c.Text()) })
	if n, err := b3.ReplayFile(path); err != nil || n != 1 || got[0] != "one" {
		t.Fatalf("%d %v %v", n, err, got)
	}
	if _, err := b3.ReplayFile(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing file")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestRecorderFailureWarnsOnceAndNeverBreaksHandling(t *testing.T) {
	f, _ := newFake(t)
	var logs bytes.Buffer
	b := New(testToken).BaseURL(f.srv.URL).Logger(slog.New(slog.NewTextHandler(&logs, nil))).Recorder(NewRecorder(failWriter{})).MustGo()
	n := 0
	b.On().Msg().Do(func(c *Ctx) { n++ })
	b.Process(msgUpdate(1, "a"))
	b.Process(msgUpdate(1, "b"))
	if n != 2 || strings.Count(logs.String(), "recording failed") != 1 {
		t.Fatalf("handled=%d logs=%s", n, logs.String())
	}
}

func TestChatRateLimitsPerChatOnly(t *testing.T) {
	f, _ := newFake(t)
	f.results["sendMessage"] = okMsg
	b := New(testToken).BaseURL(f.srv.URL).Quiet().ChatRate(20, 1).MustGo()

	start := time.Now()
	for range 5 {
		if _, err := b.Send(1).Text("x").Go(); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took < 180*time.Millisecond {
		t.Fatalf("5 sends to one chat at 20/s need ~200ms, took %s", took)
	}
	start = time.Now()
	for chat := int64(10); chat < 15; chat++ {
		if _, err := b.Send(chat).Text("x").Go(); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took > 120*time.Millisecond {
		t.Fatalf("different chats must not slow each other, took %s", took)
	}
	// non-message methods are not limited
	start = time.Now()
	for range 5 {
		_, _ = b.Delete(1, 1).Go()
	}
	if time.Since(start) > 120*time.Millisecond {
		t.Fatal("deleteMessage is not rate limited")
	}
	// a cancelled context aborts the wait
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	for range 3 {
		_, _ = b.Send(1).Context(ctx).Text("x").Go()
	}
	if _, err := b.Send(1).Context(ctx).Text("x").Go(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline while waiting, got %v", err)
	}
}

func TestNameAppearsInLogs(t *testing.T) {
	f, _ := newFake(t)
	var logs bytes.Buffer
	b := New(testToken).BaseURL(f.srv.URL).Name("support").Logger(slog.New(slog.NewTextHandler(&logs, nil))).MustGo()
	b.log.Info("hello")
	if b.Name() != "support" || !strings.Contains(logs.String(), "bot=support") || !strings.Contains(logs.String(), "component=gobale") {
		t.Fatal(logs.String())
	}
}

func TestFleetPollingRunsAllBotsAndStopsTogether(t *testing.T) {
	ps1 := newPollServer(t, updatesBatch(1, 10))
	ps2 := newPollServer(t, updatesBatch(1, 20))
	ctx, cancel := context.WithCancel(context.Background())
	var handled atomic.Int32
	var stops atomic.Int32
	mk := func(ps *pollServer, name string) *Bot {
		b := New("1:" + name).BaseURL(ps.srv.URL).Name(name).Quiet().MustGo()
		b.On().Cmd("slow").Do(func(c *Ctx) {
			if handled.Add(1) == 2 {
				cancel()
			}
		})
		b.On().Stop().Do(func(*Bot) { stops.Add(1) })
		return b
	}
	err := Fleet(mk(ps1, "a"), mk(ps2, "b")).Context(ctx).Polling().Timeout(1).Go()
	if err != nil {
		t.Fatal(err)
	}
	if handled.Load() != 2 || stops.Load() != 2 {
		t.Fatalf("handled=%d stops=%d", handled.Load(), stops.Load())
	}
	if len(ackCalls(ps1, 11)) != 1 || len(ackCalls(ps2, 21)) != 1 {
		t.Fatal("each bot must acknowledge its own updates")
	}
}

func TestFleetOneBotFailingDoesNotStopOthers(t *testing.T) {
	good := newPollServer(t, "[]")
	bad := newPollServer(t, "[]")
	bad.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	})
	ctx, cancel := context.WithCancel(context.Background())
	goodBot := New("1:good").BaseURL(good.srv.URL).Name("good").Quiet().MustGo()
	badBot := New("2:bad").BaseURL(bad.srv.URL).Name("bad").Quiet().MustGo()
	done := make(chan error, 1)
	go func() { done <- Fleet(goodBot, badBot).Context(ctx).Polling().Timeout(1).Go() }()
	// the good bot keeps polling after the bad one died
	deadline := time.Now().Add(3 * time.Second)
	for len(good.find("getUpdates", nil)) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("good bot stopped polling")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	err := <-done
	var ae *APIError
	if err == nil || !errors.As(err, &ae) || ae.Code != 401 || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("expected the bad bot's 401 to be reported: %v", err)
	}
	// FailFast stops the others as soon as one fails
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	begin := time.Now()
	err = Fleet(goodBot2(good), badBot2(bad)).Context(ctx2).Polling().Timeout(1).FailFast().Go()
	if err == nil || time.Since(begin) > 3*time.Second {
		t.Fatalf("FailFast must end quickly with an error: %v after %s", err, time.Since(begin))
	}
	if err := (&FleetChain{}).Polling().Go(); err == nil {
		t.Fatal("empty fleet")
	}
}

func goodBot2(ps *pollServer) *Bot {
	return New("3:good").BaseURL(ps.srv.URL).Name("good").Quiet().MustGo()
}
func badBot2(ps *pollServer) *Bot {
	return New("4:bad").BaseURL(ps.srv.URL).Name("bad").Quiet().MustGo()
}

func TestFleetWebhookServesEachBotOnItsOwnPath(t *testing.T) {
	ps1, ps2 := newPollServer(t, "[]"), newPollServer(t, "[]")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no local port")
	}
	addr := ln.Addr().String()
	ln.Close()

	var mu sync.Mutex
	got := map[string]string{}
	mk := func(ps *pollServer, name string) *Bot {
		b := New("5:" + name).BaseURL(ps.srv.URL).Name(name).Quiet().MustGo()
		b.On().Msg().Do(func(c *Ctx) { mu.Lock(); got[name] = c.Text(); mu.Unlock() })
		return b
	}
	b1, b2 := mk(ps1, "one"), mk(ps2, "two")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Fleet(b1, b2).Context(ctx).Webhook().URL("https://example.com/hooks").Addr(addr).Go() }()

	post := func(path, text string) {
		body := `{"update_id":1,"message":{"message_id":1,"text":"` + text + `","date":1,"chat":{"id":5,"type":"private"},"from":{"id":5,"first_name":"a"}}}`
		var resp *http.Response
		var err error
		for range 100 {
			resp, err = http.Post("http://"+addr+path, "application/json", strings.NewReader(body))
			if err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("post %s: %v %v", path, err, resp)
		}
		resp.Body.Close()
	}
	post(b1.WebhookPath(), "for-one")
	post(b2.WebhookPath(), "for-two")
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		ok := len(got) == 2
		mu.Unlock()
		if ok {
			break
		}
	}
	mu.Lock()
	if got["one"] != "for-one" || got["two"] != "for-two" {
		t.Fatalf("%v", got)
	}
	mu.Unlock()
	if hooks := ps1.find("setWebhook", nil); len(hooks) != 1 || !strings.HasPrefix(hooks[0].Body["url"].(string), "https://example.com/hooks/") {
		t.Fatalf("%v", hooks)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := Fleet(b1).Webhook().URL("http://x").Go(); err == nil {
		t.Fatal("webhook needs https")
	}
}

func TestFleetRejectsSharedTokens(t *testing.T) {
	f, _ := newFake(t)
	a := New(testToken).BaseURL(f.srv.URL).Name("a").Quiet().MustGo()
	b := New(testToken).BaseURL(f.srv.URL).Name("b").Quiet().MustGo()
	err := Fleet(a, b).Polling().Go()
	if err == nil || !strings.Contains(err.Error(), "same token") {
		t.Fatalf("%v", err)
	}
	if err := Fleet(a, b).Webhook().URL("https://x.y").Go(); err == nil || !strings.Contains(err.Error(), "same token") {
		t.Fatalf("%v", err)
	}
}
