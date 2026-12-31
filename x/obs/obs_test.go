package obs_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/obs"
)

func TestMetricsAndEndpoints(t *testing.T) {
	m := obs.New()
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Observer(m) })
	m.Attach(tt.Bot)
	tt.Bot.On().Cmd("a").Do(func(c *gobale.Ctx) { c.Say("x") })
	tt.Bot.On().Cmd("p").Do(func(c *gobale.Ctx) { panic("boom") })
	tt.User(1).Says("/a").Says("/a").Says("/p")

	out := m.Render()
	for _, want := range []string{
		`gobale_updates_total{kind="text"} 3`, "gobale_update_panics_total 1", `gobale_api_calls_total{method="sendMessage",status="ok"} 2`,
		"gobale_update_seconds_count 3", `gobale_update_seconds_bucket{le="+Inf"} 3`, "gobale_queue_capacity 4096", "gobale_uptime_seconds",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	h := m.Handler()
	for path, code := range map[string]int{"/metrics": 200, "/healthz": 200, "/readyz": 200} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != code {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestHealthTurnsRedWhenAPIStops(t *testing.T) {
	m := obs.New().StaleAfter(60 * time.Millisecond)
	m.ObserveAPI("getMe", time.Millisecond, nil)
	get := func() int {
		rec := httptest.NewRecorder()
		m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		return rec.Code
	}
	if get() != 200 {
		t.Fatal("fresh success is healthy")
	}
	time.Sleep(100 * time.Millisecond)
	m.ObserveAPI("sendMessage", time.Millisecond, http.ErrHandlerTimeout)
	if get() != http.StatusServiceUnavailable {
		t.Fatal("only failing calls for longer than StaleAfter must be unhealthy")
	}
	m.ObserveAPI("getMe", time.Millisecond, nil)
	if get() != 200 {
		t.Fatal("recovers after a success")
	}
}

func TestReporterThrottlesAndSendsToOwners(t *testing.T) {
	r := obs.NewReporter(77).Every(time.Hour)
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.OnError(r.OnError) })
	tt.Bot.On().Cmd("p").Do(func(c *gobale.Ctx) { panic("kaboom") })
	tt.User(1).Says("/p").Says("/p")
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && len(tt.Chat(77)) == 0; time.Sleep(10 * time.Millisecond) {
	}
	time.Sleep(50 * time.Millisecond)
	if msgs := tt.Chat(77); len(msgs) != 1 || !strings.Contains(msgs[0].Text, "kaboom") || !strings.Contains(msgs[0].Text, "کاربر: 1") {
		t.Fatalf("%v", tt.Chat(77))
	}
}
