package gobale

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// pollServer serves one batch of updates, then empty long polls, and records every call
type pollServer struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []apiCall
	batch string
	sent  bool
}

func newPollServer(t *testing.T, batch string) *pollServer {
	t.Helper()
	ps := &pollServer{batch: batch}
	ps.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		parts := strings.Split(r.URL.Path, "/")
		c := apiCall{Method: parts[len(parts)-1], Raw: string(raw)}
		_ = json.Unmarshal(raw, &c.Body)
		ps.mu.Lock()
		ps.calls = append(ps.calls, c)
		first := !ps.sent
		if c.Method == "getUpdates" && first {
			ps.sent = true
		}
		ps.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch c.Method {
		case "getMe":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"B","username":"b_bot"}}`))
		case "getUpdates":
			if first {
				_, _ = w.Write([]byte(`{"ok":true,"result":` + ps.batch + `}`))
				return
			}
			select {
			case <-time.After(40 * time.Millisecond):
			case <-r.Context().Done():
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
		case "sendMessage":
			_, _ = w.Write([]byte(okMsg))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	t.Cleanup(ps.srv.Close)
	return ps
}

func (ps *pollServer) find(method string, pred func(apiCall) bool) []apiCall {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	var out []apiCall
	for _, c := range ps.calls {
		if c.Method == method && (pred == nil || pred(c)) {
			out = append(out, c)
		}
	}
	return out
}

func updatesBatch(n int, firstID int64) string {
	var items []string
	for i := 0; i < n; i++ {
		chat := int64(100 + i%3)
		items = append(items, `{"update_id":`+itoa(firstID+int64(i))+`,"message":{"message_id":`+itoa(int64(i+1))+`,"text":"/slow","date":1,"chat":{"id":`+itoa(chat)+`,"type":"private"},"from":{"id":`+itoa(chat)+`,"first_name":"x"}}}`)
	}
	return "[" + strings.Join(items, ",") + "]"
}

func ackCalls(ps *pollServer, offset int64) []apiCall {
	return ps.find("getUpdates", func(c apiCall) bool {
		to, _ := c.Body["timeout"].(float64)
		off, _ := c.Body["offset"].(float64)
		return to == 0 && int64(off) == offset
	})
}

func TestGracefulPollingShutdown(t *testing.T) {
	ps := newPollServer(t, updatesBatch(6, 10))
	base := runtime.NumGoroutine()
	var started, finished atomic.Int32
	var stopAfterAll atomic.Int64 // finished count when the stop hook ran
	ctx, cancel := context.WithCancel(context.Background())
	b := New(testToken).BaseURL(ps.srv.URL).Quiet().ShutdownTimeout(3 * time.Second).MustGo()
	b.On().Cmd("slow").Do(func(c *Ctx) {
		if started.Add(1) == 6 {
			cancel() // every update is queued: simulate SIGTERM
		}
		time.Sleep(150 * time.Millisecond)
		_, _ = c.Reply().Text("done").Temp(time.Hour).Go()
		finished.Add(1)
	})
	b.On().Stop().Do(func(b *Bot) {
		stopAfterAll.Store(int64(finished.Load()))
		// the API must still work inside stop hooks
		if _, err := b.Send(1).Text("bye").Go(); err != nil {
			t.Errorf("stop hook cannot use the API: %v", err)
		}
	})

	if err := b.Run().Context(ctx).Polling().Timeout(1).Go(); err != nil {
		t.Fatal(err)
	}
	if finished.Load() != 6 || stopAfterAll.Load() != 6 {
		t.Fatalf("handlers finished=%d, before stop hook=%d", finished.Load(), stopAfterAll.Load())
	}
	if n := len(ackCalls(ps, 16)); n != 1 {
		t.Fatalf("want one final ack with offset 16, got %d", n)
	}
	if n := len(ps.find("deleteMessage", nil)); n != 6 {
		t.Fatalf("temp messages must be flushed on stop, deleted %d", n)
	}
	if bye := ps.find("sendMessage", func(c apiCall) bool { return c.Body["text"] == "bye" }); len(bye) != 1 {
		t.Fatal("stop hook message missing")
	}
	// no goroutines left behind
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > base+4 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > base+4 {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutine leak: base %d now %d\n%s", base, n, buf[:runtime.Stack(buf, true)])
	}
}

func TestShutdownTimeoutCancelsAndSkipsAck(t *testing.T) {
	ps := newPollServer(t, updatesBatch(1, 10))
	ctx, cancel := context.WithCancel(context.Background())
	b := New(testToken).BaseURL(ps.srv.URL).Quiet().ShutdownTimeout(150 * time.Millisecond).MustGo()
	stuckEnded := make(chan struct{})
	b.On().Cmd("slow").Do(func(c *Ctx) {
		cancel()
		<-c.Context().Done() // only released when the bot cancels in-flight work
		close(stuckEnded)
	})
	begin := time.Now()
	if err := b.Run().Context(ctx).Polling().Timeout(1).Go(); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Fatalf("shutdown must respect its timeout, took %s", took)
	}
	select {
	case <-stuckEnded:
	case <-time.After(2 * time.Second):
		t.Fatal("stuck handler context was never cancelled")
	}
	if n := len(ackCalls(ps, 11)); n != 0 {
		t.Fatalf("no ack allowed after a failed drain, got %d", n)
	}
}

func TestWebhookHandlerRefusesWhenClosing(t *testing.T) {
	f, b := newFake(t)
	_ = f
	ran := make(chan struct{}, 2)
	b.On().Cmd("x").Do(func(c *Ctx) { ran <- struct{}{} })
	post := func() int {
		rec := httptest.NewRecorder()
		body := `{"update_id":9,"message":{"message_id":1,"text":"/x","date":1,"chat":{"id":1,"type":"private"},"from":{"id":1,"first_name":"a"}}}`
		b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body)))
		return rec.Code
	}
	b.closing.Store(true)
	if code := post(); code != http.StatusServiceUnavailable {
		t.Fatalf("closing: %d", code)
	}
	b.closing.Store(false)
	// the refused delivery was not remembered, so Bale's retry is accepted
	if code := post(); code != http.StatusOK {
		t.Fatalf("retry: %d", code)
	}
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("retried update was not processed")
	}
	// a duplicate delivery is acknowledged but processed once
	if code := post(); code != http.StatusOK {
		t.Fatalf("dup: %d", code)
	}
	select {
	case <-ran:
		t.Fatal("duplicate update processed twice")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestDedupeIgnoresZeroID(t *testing.T) {
	_, b := newFake(t)
	var n atomic.Int32
	b.On().Cmd("x").Do(func(c *Ctx) { n.Add(1) })
	for i := 0; i < 2; i++ {
		u := msgUpdate(1, "/x")
		u.UpdateID = 0
		b.Push(u)
	}
	for i := 0; i < 2; i++ {
		u := msgUpdate(2, "/x")
		u.UpdateID = 5
		b.Push(u)
	}
	b.shutdown(nil)
	if n.Load() != 3 {
		t.Fatalf("want 3 (two id-less + one deduped), got %d", n.Load())
	}
}

func TestBackgroundGoroutinesAreAwaited(t *testing.T) {
	_, b := newFake(t)
	var done atomic.Bool
	b.Go(func() { time.Sleep(120 * time.Millisecond); done.Store(true) })
	b.shutdown(nil)
	if !done.Load() {
		t.Fatal("shutdown must wait for Bot.Go work")
	}
	b.shutdown(nil) // second call is a no-op
}

type closeTracker struct {
	http.RoundTripper
	closed atomic.Int32
}

func (c *closeTracker) CloseIdleConnections() { c.closed.Add(1) }

func TestShutdownClosesIdleConnections(t *testing.T) {
	f, _ := newFake(t)
	ct := &closeTracker{RoundTripper: http.DefaultTransport}
	b := New(testToken).BaseURL(f.srv.URL).Quiet().HTTPClient(&http.Client{Transport: ct}).MustGo()
	b.shutdown(nil)
	if ct.closed.Load() == 0 {
		t.Fatal("idle connections were not closed")
	}
}

func TestTempMessagesKeptWhenRequested(t *testing.T) {
	for _, keep := range []bool{false, true} {
		f, _ := newFake(t)
		f.results["sendMessage"] = okMsg
		bl := New(testToken).BaseURL(f.srv.URL).Quiet()
		if keep {
			bl.KeepTempOnStop()
		}
		b := bl.MustGo()
		if _, err := b.Send(1).Text("x").Temp(time.Hour).Go(); err != nil {
			t.Fatal(err)
		}
		b.shutdown(nil)
		if got := f.count("deleteMessage"); (got == 1) == keep {
			t.Fatalf("keep=%v deleteMessage calls=%d", keep, got)
		}
	}
}

func TestHandlerTimeoutCancelsContext(t *testing.T) {
	f, _ := newFake(t)
	b := New(testToken).BaseURL(f.srv.URL).Quiet().HandlerTimeout(80 * time.Millisecond).MustGo()
	var waited time.Duration
	b.On().Cmd("x").Do(func(c *Ctx) {
		start := time.Now()
		<-c.Context().Done()
		waited = time.Since(start)
	})
	run(b, msgUpdate(1, "/x"))
	if waited < 60*time.Millisecond || waited > time.Second {
		t.Fatalf("waited %s", waited)
	}
}

func TestSweepAdminCache(t *testing.T) {
	_, b := newFake(t)
	b.adminCache.Store(adminKey{1, 1}, adminVal{ok: true, until: time.Now().Add(-time.Minute)})
	b.adminCache.Store(adminKey{1, 2}, adminVal{ok: true, until: time.Now().Add(time.Minute)})
	b.sweepAdminCache()
	if _, ok := b.adminCache.Load(adminKey{1, 1}); ok {
		t.Fatal("expired entry kept")
	}
	if _, ok := b.adminCache.Load(adminKey{1, 2}); !ok {
		t.Fatal("live entry removed")
	}
}

func TestStressOrderAndCompletion(t *testing.T) {
	f, _ := newFake(t)
	b := New(testToken).BaseURL(f.srv.URL).Quiet().Workers(16).MustGo()
	const chats, per = 60, 30
	var mu sync.Mutex
	last := map[int64]int{}
	var total atomic.Int32
	var bad atomic.Int32
	b.On().Msg().Do(func(c *Ctx) {
		n := int(c.Message.MessageID)
		mu.Lock()
		if n != last[c.ChatID()]+1 {
			bad.Add(1)
		}
		last[c.ChatID()] = n
		mu.Unlock()
		total.Add(1)
	})
	id := int64(0)
	for i := 1; i <= per; i++ {
		for ch := int64(1); ch <= chats; ch++ {
			id++
			b.Push(&Update{UpdateID: id, Message: &Message{MessageID: int64(i), Text: "m", Chat: Chat{ID: ch, Type: ChatPrivate}, From: &User{ID: ch}}})
		}
	}
	b.shutdown(nil)
	if total.Load() != chats*per || bad.Load() != 0 {
		t.Fatalf("processed %d/%d, out of order %d", total.Load(), chats*per, bad.Load())
	}
}

func BenchmarkHandleCommand(bch *testing.B) {
	b := New(testToken).Quiet().MustGo()
	b.On().Use(func(c *Ctx) { c.Next() })
	b.On().Cmd("ping").Do(func(c *Ctx) { _ = c.Arg(0) })
	u := msgUpdate(1, "/ping a b")
	bch.ReportAllocs()
	for bch.Loop() {
		b.handle(u)
	}
}

func BenchmarkPushThroughput(bch *testing.B) {
	b := New(testToken).Quiet().Workers(64).MustGo()
	var n atomic.Int64
	b.On().Msg().Do(func(c *Ctx) { n.Add(1) })
	bch.ReportAllocs()
	for i := 0; bch.Loop(); i++ {
		b.Push(&Update{UpdateID: int64(i + 1), Message: &Message{MessageID: 1, Text: "x", Chat: Chat{ID: int64(i%500 + 1)}, From: &User{ID: 1}}})
	}
	b.exec.wait(time.Minute)
}

func BenchmarkSendText(bch *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(okMsg))
	}))
	defer srv.Close()
	b := New(testToken).BaseURL(srv.URL).Quiet().MustGo()
	bch.ReportAllocs()
	for bch.Loop() {
		if _, err := b.Send(1).Text("hello").Buttons("a", "b").Go(); err != nil {
			bch.Fatal(err)
		}
	}
}

func BenchmarkSplitTextLong(bch *testing.B) {
	text := strings.Repeat("سلام دنیا\n", 3000)
	bch.ReportAllocs()
	for bch.Loop() {
		_ = splitText(text, MaxTextLength)
	}
}

func TestRealSIGINTStopsRunCleanly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("self-signalling is not supported on Windows")
	}
	ps := newPollServer(t, "[]")
	b := New(testToken).BaseURL(ps.srv.URL).Quiet().MustGo()
	stopped := make(chan struct{})
	b.On().Stop().Do(func(*Bot) { close(stopped) })
	done := make(chan error, 1)
	go func() { done <- b.Run().Polling().Timeout(1).Go() }()
	deadline := time.Now().Add(3 * time.Second)
	for len(ps.find("getUpdates", nil)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("polling never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	p, err := os.FindProcess(os.Getpid())
	if err != nil || p.Signal(os.Interrupt) != nil {
		t.Skip("cannot signal own process here")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop on SIGINT")
	}
	select {
	case <-stopped:
	default:
		t.Fatal("stop hook did not run")
	}
}
