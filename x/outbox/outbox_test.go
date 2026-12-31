package outbox_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/outbox"
)

func TestRetriesDropFailAndStats(t *testing.T) {
	q := outbox.New().Rate(0).Workers(2).Retries(2).Start(context.Background())
	var flaky atomic.Int32
	var mu sync.Mutex
	res := map[string]outbox.Result{}
	done := func(r outbox.Result) { mu.Lock(); res[r.Name] = r; mu.Unlock() }
	_ = q.Do(outbox.Job{Name: "flaky", Done: done, Run: func(context.Context) error {
		if flaky.Add(1) < 3 {
			return &gobale.APIError{Code: 502}
		}
		return nil
	}})
	_ = q.Do(outbox.Job{Name: "blocked", Done: done, Run: func(context.Context) error { return &gobale.APIError{Code: 403} }})
	_ = q.Do(outbox.Job{Name: "bad", Done: done, Run: func(context.Context) error { return &gobale.APIError{Code: 400} }})
	_ = q.Do(outbox.Job{Name: "always", Done: done, Run: func(context.Context) error { return &gobale.APIError{Code: 500} }})
	_ = q.Do(outbox.Job{Name: "panic", Done: done, Run: func(context.Context) error { panic("x") }})
	if !q.Stop(15 * time.Second) {
		t.Fatal("drain timed out")
	}
	mu.Lock()
	defer mu.Unlock()
	if r := res["flaky"]; r.Err != nil || r.Attempts != 3 {
		t.Fatalf("flaky %+v", r)
	}
	if r := res["blocked"]; r.Verdict != outbox.Drop || r.Attempts != 1 {
		t.Fatalf("blocked %+v", r)
	}
	if r := res["bad"]; r.Verdict != outbox.Fail || r.Attempts != 1 {
		t.Fatalf("bad %+v", r)
	}
	if r := res["always"]; r.Verdict != outbox.Fail || r.Attempts != 3 {
		t.Fatalf("always %+v", r)
	}
	if res["panic"].Err == nil {
		t.Fatal("a panicking job must be reported, not crash the worker")
	}
	st := q.Stats()
	if st.Sent != 1 || st.Dropped != 1 || st.Failed != 3 || st.Retries != 4 || st.Queued != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestRateLimitFullAndStop(t *testing.T) {
	q := outbox.New().Rate(50).Workers(4).Buffer(3).Start(context.Background())
	start := time.Now()
	var n atomic.Int32
	for i := 0; i < 11; i++ {
		for {
			err := q.Do(outbox.Job{Run: func(context.Context) error { n.Add(1); return nil }})
			if err == nil {
				break
			}
			if !errors.Is(err, outbox.ErrFull) {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	q.Stop(5 * time.Second)
	if n.Load() != 11 {
		t.Fatalf("ran %d", n.Load())
	}
	if took := time.Since(start); took < 180*time.Millisecond {
		t.Fatalf("11 jobs at 50/s need at least 200ms, took %s", took)
	}
	if err := q.Do(outbox.Job{Run: func(context.Context) error { return nil }}); !errors.Is(err, outbox.ErrStopped) {
		t.Fatalf("after Stop: %v", err)
	}
}

func TestBaleSenderDetectsBlockedUsers(t *testing.T) {
	tt := gobaletest.New(t)
	q := outbox.New().Rate(0).Start(context.Background())
	var blocked atomic.Int64
	s := q.Bale(tt.Bot).OnBlocked(func(chat int64) { blocked.Store(chat) })
	_ = s.Text(7, "سلام")
	q.Stop(5 * time.Second)
	tt.ExpectText(7, "سلام")
	tt.StubError("sendMessage", 403, "Forbidden: bot was blocked by the user")
	q2 := outbox.New().Rate(0).Start(context.Background())
	s2 := q2.Bale(tt.Bot).OnBlocked(func(chat int64) { blocked.Store(chat) })
	_ = s2.Text(8, "x")
	q2.Stop(5 * time.Second)
	if blocked.Load() != 8 || q2.Stats().Dropped != 1 {
		t.Fatalf("blocked=%d %+v", blocked.Load(), q2.Stats())
	}
}

func TestSafirSenderRetriesWithSameRequestID(t *testing.T) {
	var mu sync.Mutex
	var ids []string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		buf := make([]byte, 4096)
		k, _ := r.Body.Read(buf)
		body := string(buf[:k])
		mu.Lock()
		ids = append(ids, body)
		mu.Unlock()
		if n == 1 {
			_, _ = w.Write([]byte(`{"error_data":[{"phone_number":"989121112233","code":3,"description":"RateLimitExceeded"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"message_id":"m1"}`))
	}))
	defer srv.Close()
	q := outbox.New().Rate(0).Start(context.Background())
	sf := gobale.NewSafir("k", 1).BaseURL(srv.URL)
	if err := q.Safir(sf).OTP("09121112233", "1234"); err != nil {
		t.Fatal(err)
	}
	q.Stop(10 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(ids) != 2 || q.Stats().Sent != 1 {
		t.Fatalf("calls=%d %+v", len(ids), q.Stats())
	}
	rid := func(b string) string { i := indexOf(b, `"request_id":"`); return b[i : i+40] }
	if rid(ids[0]) != rid(ids[1]) {
		t.Fatalf("request id changed between attempts:\n%s\n%s", ids[0], ids[1])
	}
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return 0
}

func TestClassifyNetworkErrors(t *testing.T) {
	dial := &url.Error{Op: "Post", URL: "u", Err: &net.OpError{Op: "dial", Err: context.DeadlineExceeded}}
	if outbox.DefaultClassify(dial) != outbox.Retry {
		t.Fatal("a failed connect was never sent and must be retried")
	}
	read := &url.Error{Op: "Post", URL: "u", Err: context.DeadlineExceeded}
	if outbox.DefaultClassify(read) != outbox.Fail {
		t.Fatal("an ambiguous timeout must not be resent")
	}
}
