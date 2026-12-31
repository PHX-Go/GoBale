// Package obs exposes Prometheus metrics and health endpoints for a bot, and reports panics to the owners
package obs

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type hist struct {
	counts [11]uint64
	sum    float64
	n      uint64
}

func (h *hist) observe(d time.Duration) {
	s := d.Seconds()
	for i, b := range buckets {
		if s <= b {
			h.counts[i]++
		}
	}
	h.sum += s
	h.n++
}

// Metrics implements gobale.Observer; pass it to Builder.Observer and mount Handler
type Metrics struct {
	mu       sync.Mutex
	updates  map[string]uint64
	panics   uint64
	updDur   hist
	api      map[string]uint64 // method|ok or method|error
	apiDur   hist
	started  time.Time
	lastOK   atomic.Int64
	lastCall atomic.Int64
	bot      atomic.Pointer[gobale.Bot]
	stale    time.Duration
}

// New creates the collector
func New() *Metrics {
	return &Metrics{updates: map[string]uint64{}, api: map[string]uint64{}, started: time.Now(), stale: 5 * time.Minute}
}

// StaleAfter sets how long without a successful API call makes /healthz fail (default 5 minutes)
func (m *Metrics) StaleAfter(d time.Duration) *Metrics { m.stale = d; return m }

// Attach gives the collector the bot for queue gauges
func (m *Metrics) Attach(bot *gobale.Bot) *Metrics { m.bot.Store(bot); return m }

// ObserveUpdate implements gobale.Observer
func (m *Metrics) ObserveUpdate(kind string, took time.Duration, panicked bool) {
	m.mu.Lock()
	m.updates[kind]++
	if panicked {
		m.panics++
	}
	m.updDur.observe(took)
	m.mu.Unlock()
}

// ObserveAPI implements gobale.Observer
func (m *Metrics) ObserveAPI(method string, took time.Duration, err error) {
	status := "ok"
	if err != nil {
		status = "error"
	}
	now := time.Now().UnixNano()
	m.lastCall.Store(now)
	if err == nil {
		m.lastOK.Store(now)
	}
	m.mu.Lock()
	m.api[method+"|"+status]++
	m.apiDur.observe(took)
	m.mu.Unlock()
}

func writeHist(sb *strings.Builder, name, help string, h *hist) {
	fmt.Fprintf(sb, "# HELP %s %s\n# TYPE %s histogram\n", name, help, name)
	for i, b := range buckets {
		fmt.Fprintf(sb, "%s_bucket{le=\"%g\"} %d\n", name, b, h.counts[i])
	}
	fmt.Fprintf(sb, "%s_bucket{le=\"+Inf\"} %d\n%s_sum %g\n%s_count %d\n", name, h.n, name, h.sum, name, h.n)
}

func esc(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) }

// Render returns the metrics in Prometheus text format
func (m *Metrics) Render() string {
	var sb strings.Builder
	m.mu.Lock()
	sb.WriteString("# HELP gobale_updates_total Updates handled by kind.\n# TYPE gobale_updates_total counter\n")
	kinds := make([]string, 0, len(m.updates))
	for k := range m.updates {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		fmt.Fprintf(&sb, "gobale_updates_total{kind=\"%s\"} %d\n", esc(k), m.updates[k])
	}
	fmt.Fprintf(&sb, "# HELP gobale_update_panics_total Handler panics.\n# TYPE gobale_update_panics_total counter\ngobale_update_panics_total %d\n", m.panics)
	writeHist(&sb, "gobale_update_seconds", "Update handling time.", &m.updDur)
	sb.WriteString("# HELP gobale_api_calls_total Bale API calls.\n# TYPE gobale_api_calls_total counter\n")
	keys := make([]string, 0, len(m.api))
	for k := range m.api {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		method, status, _ := strings.Cut(k, "|")
		fmt.Fprintf(&sb, "gobale_api_calls_total{method=\"%s\",status=\"%s\"} %d\n", esc(method), status, m.api[k])
	}
	writeHist(&sb, "gobale_api_seconds", "Bale API call time.", &m.apiDur)
	m.mu.Unlock()
	if b := m.bot.Load(); b != nil {
		st := b.Stats()
		fmt.Fprintf(&sb, "# TYPE gobale_handlers_running gauge\ngobale_handlers_running %d\n# TYPE gobale_queue_length gauge\ngobale_queue_length %d\n# TYPE gobale_queue_capacity gauge\ngobale_queue_capacity %d\n",
			st.Running, st.Queued, st.QueueCap)
	}
	fmt.Fprintf(&sb, "# TYPE gobale_uptime_seconds gauge\ngobale_uptime_seconds %d\n", int(time.Since(m.started).Seconds()))
	return sb.String()
}

// healthy is false when the bot is attached but Bale calls have been failing for StaleAfter
func (m *Metrics) healthy() (bool, string) {
	last := m.lastOK.Load()
	switch {
	case last != 0 && time.Since(time.Unix(0, last)) <= m.stale:
		return true, "ok"
	case last == 0 && time.Since(m.started) <= m.stale:
		return true, "starting"
	case m.lastCall.Load() == 0:
		return true, "idle" // no API traffic is normal for a webhook bot without users
	}
	return false, "no successful Bale API call for " + m.stale.String()
}

// Handler serves /metrics, /healthz and /readyz; mount it on a private port
func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(m.Render()))
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ok, why := m.healthy()
		if !ok {
			http.Error(w, why, http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(why))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if b := m.bot.Load(); b != nil {
			if st := b.Stats(); st.QueueCap > 0 && st.Queued*10 >= st.QueueCap*9 {
				http.Error(w, "update queue is nearly full", http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ready"))
	})
	return mux
}

// Reporter sends handler errors to the bot owners, at most once per minute per distinct error
type Reporter struct {
	owners []int64
	every  time.Duration
	mu     sync.Mutex
	last   map[string]time.Time
}

// NewReporter creates a reporter for the given owner chats
func NewReporter(owners ...int64) *Reporter {
	return &Reporter{owners: owners, every: time.Minute, last: map[string]time.Time{}}
}

// Every changes the per-error throttle (default one minute)
func (r *Reporter) Every(d time.Duration) *Reporter { r.every = d; return r }

// OnError is a Builder.OnError hook
func (r *Reporter) OnError(err error, c *gobale.Ctx) {
	if c == nil || c.Bot == nil {
		return
	}
	sum := sha1.Sum([]byte(err.Error()))
	key := hex.EncodeToString(sum[:6])
	r.mu.Lock()
	if t, ok := r.last[key]; ok && time.Since(t) < r.every {
		r.mu.Unlock()
		return
	}
	if len(r.last) > 512 {
		for k, t := range r.last {
			if time.Since(t) > r.every {
				delete(r.last, k)
			}
		}
	}
	r.last[key] = time.Now()
	r.mu.Unlock()
	text := fmt.Sprintf("⚠️ خطا در بات\n%s\nکاربر: %d | چت: %d | آپدیت: %d", truncate(err.Error(), 600), c.UserID(), c.ChatID(), c.Update.UpdateID)
	for _, o := range r.owners {
		o := o
		c.Bot.Go(func() { _, _ = c.Bot.Send(o).Text(text).Go() })
	}
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
