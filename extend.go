package gobale

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// ErrCircuitOpen is returned while the API circuit breaker is open
var ErrCircuitOpen = errors.New("gobale: circuit breaker is open, Bale API calls are paused")

// Lister is an optional Store capability: list the user ids stored under one chat namespace
type Lister interface {
	List(ctx context.Context, chat int64) ([]int64, error)
}

// BatchLoader is an optional Store capability that loads every record under one chat namespace
// in a single round-trip, avoiding N+1 Load calls in extensions such as x/users.
type BatchLoader interface {
	LoadAll(ctx context.Context, chat int64) (map[int64]*SessionData, error)
}

// Locker is an optional Store capability for distributed mutual exclusion across multiple bot instances.
// Acquire tries to obtain a lock named key for ttl; ok is false when currently held elsewhere.
type Locker interface {
	Acquire(ctx context.Context, key string, ttl time.Duration) (unlock func(), ok bool, err error)
}

// OnceStore is an optional Store capability for atomic single-use keys or short rate windows across instances.
// SetOnce stores key for ttl only if it does not already exist; created is true when this call created it.
type OnceStore interface {
	SetOnce(ctx context.Context, key string, ttl time.Duration) (created bool, err error)
}

// List implements Lister
func (s *MemoryStore) List(_ context.Context, chat int64) ([]int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []int64
	for k := range s.m {
		if k.Chat == chat {
			out = append(out, k.User)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

// LoadAll implements BatchLoader
func (s *MemoryStore) LoadAll(_ context.Context, chat int64) (map[int64]*SessionData, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	reserved := IsReserved(chat)
	out := map[int64]*SessionData{}
	for k, d := range s.m {
		if k.Chat != chat {
			continue
		}
		if s.ttl > 0 && !reserved && time.Since(d.Updated) > s.ttl {
			continue
		}
		out[k.User] = d.clone()
	}
	return out, nil
}

// Observer receives measurements for metrics; implementations must be fast and goroutine-safe
type Observer interface {
	ObserveUpdate(kind string, took time.Duration, panicked bool)
	ObserveAPI(method string, took time.Duration, err error)
}

// ContextObserver is an optional extension of Observer that also receives the request context
// (handy for tracing or correlation ids). When implemented, its Context methods are called instead of Observer's.
type ContextObserver interface {
	Observer
	ObserveUpdateContext(ctx context.Context, kind string, took time.Duration, panicked bool)
	ObserveAPIContext(ctx context.Context, method string, took time.Duration, err error)
}

// Observer installs a metrics observer
func (b *Builder) Observer(o Observer) *Builder {
	b.obs = o
	return b
}

// CircuitBreaker pauses API calls for cooldown after threshold consecutive server or network failures
func (b *Builder) CircuitBreaker(threshold int, cooldown time.Duration) *Builder {
	if threshold > 0 && cooldown > 0 {
		b.breaker = &breaker{threshold: threshold, cooldown: cooldown}
	}
	return b
}

type breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	fails     int
	openUntil time.Time
}

func (br *breaker) allow() bool {
	if br == nil {
		return true
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	return !time.Now().Before(br.openUntil)
}

func (br *breaker) record(err error) {
	if br == nil {
		return
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	if err == nil {
		br.fails = 0
		return
	}
	if !isOutage(err) {
		return
	}
	br.fails++
	if br.fails >= br.threshold {
		br.openUntil = time.Now().Add(br.cooldown)
		// after the cooldown a single further failure reopens it
		br.fails = br.threshold - 1
	}
}

// isOutage separates Bale or network trouble from caller mistakes (4xx) and cancellations
func isOutage(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrCircuitOpen) {
		return false
	}
	if ae, ok := IsAPIError(err); ok {
		return ae.Code >= 500
	}
	return true
}

// Stats is a snapshot of the dispatcher load
type Stats struct {
	Workers  int // concurrency limit
	Running  int // handlers executing now
	Queued   int // updates waiting for a worker
	QueueCap int // capacity before backpressure
}

// Stats reports the dispatcher load
func (b *Bot) Stats() Stats {
	running := len(b.exec.sem)
	return Stats{
		Workers:  cap(b.exec.sem),
		Running:  running,
		Queued:   max(len(b.exec.slots)-running, 0),
		QueueCap: cap(b.exec.slots),
	}
}

// Store returns the session store (extensions keep their data in it under reserved negative chat ids)
func (b *Bot) Store() Store { return b.store }

// Process handles one update synchronously; intended for tests and custom feeders
func (b *Bot) Process(u *Update) { b.handle(u) }

// NamespaceBase marks the reserved chat-id range used by extensions to keep their own records in a Store
const NamespaceBase int64 = -1 << 60

// Namespace returns the reserved chat id of extension namespace n; records there never expire
func Namespace(n int) int64 { return NamespaceBase - int64(n) }

// IsReserved reports whether a chat id belongs to the extension namespaces
func IsReserved(chat int64) bool { return chat <= NamespaceBase }
