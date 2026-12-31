package gobale

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestScrubbedErrorKeepsChain(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	b, _ := New("123:SECRET").BaseURL(srv.URL).Go()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := b.Updates().Context(ctx).Go()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("chain lost: %v", err)
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("not a timeout: %v", err)
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		if strings.Contains(e.Error(), "SECRET") {
			t.Fatalf("token leaked: %v", e)
		}
	}
}

func TestFileReaderIsNeverReplayed(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = r.MultipartReader()
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"slow","parameters":{"retry_after":1}}`))
	}))
	defer srv.Close()
	b, _ := New("1:t").BaseURL(srv.URL).Go()
	f := FileReader("a.txt", strings.NewReader("hello"))
	_, err := b.Send(1).Doc(f).Go()
	if ae, ok := IsAPIError(err); !ok || ae.Code != 429 || hits.Load() != 1 {
		t.Fatalf("err=%v hits=%d", err, hits.Load())
	}
	if _, err := b.Send(1).Doc(f).Go(); !errors.Is(err, ErrReaderConsumed) {
		t.Fatalf("reuse: %v", err)
	}
}

func TestStringsNeverReadLocalFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	_ = os.WriteFile(p, []byte("SECRET"), 0o600)
	for _, s := range []string{p, "go.mod", "./file.go"} {
		if f, err := toInputFile(s); err != nil || f.IsUpload() {
			t.Fatalf("%q uploaded: %v", s, err)
		}
	}
}

func TestRateLimitersDoNotShareKeys(t *testing.T) {
	_, b := newFake(t)
	var first, second int
	a := DistributedRateLimit(time.Hour)
	c := DistributedRateLimit(time.Minute)
	b.On().Group(a).Cmd("a").Do(func(*Ctx) { first++ })
	b.On().Group(c).Cmd("c").Do(func(*Ctx) { second++ })
	run(b, msgUpdate(1, "/a"))
	run(b, msgUpdate(1, "/c"))
	if first != 1 || second != 1 {
		t.Fatalf("first=%d second=%d", first, second)
	}
}

func TestWalletAndStickerParams(t *testing.T) {
	f, b := newFake(t)
	f.results["refundTransaction"] = `{"ok":true,"result":{"id":7,"user_id":5,"amount":2000}}`
	r, err := b.Pay(int64(5)).Refund(5, "tx", 2000).Go()
	if err != nil || r.ID != "7" || f.last("refundTransaction").Body["amount"].(float64) != 2000 {
		t.Fatalf("%v %v", r, err)
	}
	if _, err := b.Pay(int64(5)).Refund(5, "tx", 10).Go(); err == nil {
		t.Fatal("amount below minimum accepted")
	}
	f.results["getWalletTransactions"] = `{"ok":true,"result":{"records":[{"amount":10,"creditDebit":1,"date":1}]}}`
	from := time.UnixMilli(1000)
	w, err := b.Wallet("tok").Transactions().Page(2).Between(from, from.Add(time.Second)).Go()
	body := f.last("getWalletTransactions").Body
	if err != nil || len(w.Records) != 1 || body["from_date"].(float64) != 1000 || body["to_date"].(float64) != 2000 {
		t.Fatalf("%v %v", body, err)
	}
	if id := NewRequestID(); len(id) != 36 || id[14] != '4' {
		t.Fatal(id)
	}
	f.results["createNewStickerSet"] = `{"ok":true,"result":true}`
	p := filepath.Join(t.TempDir(), "s.png")
	_ = os.WriteFile(p, []byte("PNGDATA"), 0o600)
	_, err = b.Stickers(5).CreateSet("x_by_bot", "t",
		InputSticker{Sticker: FilePath(p), Format: "static", EmojiList: []string{"a"}},
		InputSticker{Sticker: "file-id"}).Go()
	c := f.last("createNewStickerSet")
	if err != nil || !strings.Contains(c.Raw, "attach://sticker0") || !strings.Contains(c.Raw, "PNGDATA") || !strings.Contains(c.Raw, `name="sticker"`) {
		t.Fatalf("%v %s", err, c.Raw)
	}
}

func TestAckAfterHandleConfirmsOnlyFinishedUpdates(t *testing.T) {
	var early, finished atomic.Bool
	var polls atomic.Int32
	acked := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		result := `true`
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			result = `{"id":1,"is_bot":true,"username":"b"}`
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			result = `[]`
			if strings.Contains(string(body), `"offset":42`) {
				if !finished.Load() {
					early.Store(true)
				}
				if polls.Add(1) == 1 {
					close(acked)
				}
			} else {
				result = `[{"update_id":41,"message":{"message_id":1,"date":1,"text":"/slow","chat":{"id":1,"type":"private"},"from":{"id":1}}}]`
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":` + result + `}`))
	}))
	defer srv.Close()
	b, _ := New("1:t").BaseURL(srv.URL).Quiet().Go()
	b.On().Cmd("slow").Do(func(*Ctx) {
		time.Sleep(100 * time.Millisecond)
		finished.Store(true)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.Run().Context(ctx).Polling().AckAfterHandle().Go() }()
	select {
	case <-acked:
	case <-time.After(5 * time.Second):
		t.Fatal("never acknowledged")
	}
	cancel()
	if err := <-done; err != nil || early.Load() {
		t.Fatalf("err=%v acknowledged early=%v", err, early.Load())
	}
}
