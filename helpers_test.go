package gobale

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const testToken = "123456:TESTTOKEN"

type apiCall struct {
	Method string
	Body   map[string]any
	Raw    string
	Ctype  string
}

// fakeBale records calls and answers with canned results
type fakeBale struct {
	mu      sync.Mutex
	calls   []apiCall
	results map[string]string
	srv     *httptest.Server
}

func newFake(t *testing.T) (*fakeBale, *Bot) {
	t.Helper()
	f := &fakeBale{results: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		parts := strings.Split(r.URL.Path, "/")
		method := parts[len(parts)-1]
		call := apiCall{Method: method, Raw: string(raw), Ctype: r.Header.Get("Content-Type")}
		_ = json.Unmarshal(raw, &call.Body)
		f.mu.Lock()
		f.calls = append(f.calls, call)
		res, ok := f.results[method]
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !ok {
			res = `{"ok":true,"result":true}`
		}
		_, _ = w.Write([]byte(res))
	}))
	t.Cleanup(f.srv.Close)
	bot := New(testToken).BaseURL(f.srv.URL).Retries(2).MustGo()
	return f, bot
}

func (f *fakeBale) last(method string) *apiCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].Method == method {
			return &f.calls[i]
		}
	}
	return nil
}

func (f *fakeBale) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Method == method {
			n++
		}
	}
	return n
}

const okMsg = `{"ok":true,"result":{"message_id":7,"date":1,"chat":{"id":1,"type":"private"}}}`

func msgUpdate(chat int64, text string) *Update {
	return &Update{UpdateID: 1, Message: &Message{
		MessageID: 10, Text: text,
		Chat: Chat{ID: chat, Type: ChatPrivate},
		From: &User{ID: chat, FirstName: "A"},
	}}
}

// run processes one update synchronously
func run(b *Bot, u *Update) { b.handle(u) }
