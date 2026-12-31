package schedule_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/schedule"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestOneShotRunsOnceAndCancel(t *testing.T) {
	tt := gobaletest.New(t)
	s := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	var mu sync.Mutex
	var got []string
	s.Handle("remind", func(ctx context.Context, p string) { mu.Lock(); got = append(got, p); mu.Unlock() })
	if _, err := s.After(time.Second, "unknown", "x"); err == nil {
		t.Fatal("unknown handler must be rejected")
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	_, _ = s.After(30*time.Millisecond, "remind", "a")
	id, _ := s.After(30*time.Millisecond, "remind", "cancelled")
	_ = s.Cancel(id)
	_, _ = s.After(time.Hour, "remind", "later")
	waitFor(t, "job a", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 })
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != "a" || s.Pending() != 1 {
		t.Fatalf("%v pending=%d", got, s.Pending())
	}
}

func TestPersistedJobsSurviveRestart(t *testing.T) {
	tt := gobaletest.New(t)
	first := schedule.New(tt.Bot)
	first.Handle("job", func(context.Context, string) {})
	if _, err := first.At(time.Now().Add(80*time.Millisecond), "job", "payload-1"); err != nil {
		t.Fatal(err)
	}
	// a new scheduler instance (a restarted process) over the same Store picks the job up
	second := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	var got atomic.Value
	second.Handle("job", func(ctx context.Context, p string) { got.Store(p) })
	if err := second.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer second.Stop()
	waitFor(t, "restored job", func() bool { return got.Load() != nil })
	if got.Load() != "payload-1" || second.Pending() != 0 {
		t.Fatal(got.Load())
	}
	// once fired it is gone from the store: a third instance finds nothing
	third := schedule.New(tt.Bot)
	third.Handle("job", func(context.Context, string) { t.Error("must not run twice") })
	_ = third.Start(context.Background())
	time.Sleep(100 * time.Millisecond)
	third.Stop()
}

func TestOverdueDroppedAndEveryDailyAndPanic(t *testing.T) {
	tt := gobaletest.New(t)
	s := schedule.New(tt.Bot).Tick(10 * time.Millisecond).MaxLate(time.Minute)
	var late, ticks atomic.Int32
	s.Handle("late", func(context.Context, string) { late.Add(1) })
	s.Handle("boom", func(context.Context, string) { panic("x") })
	_, _ = s.At(time.Now().Add(-time.Hour), "late", "")
	_, _ = s.At(time.Now().Add(-time.Second), "boom", "")
	s.Every(20*time.Millisecond, "tick", func(context.Context) { ticks.Add(1) })
	if err := s.Daily("25:99", nil, "bad", func(context.Context) {}); err == nil {
		t.Fatal("invalid time must be rejected")
	}
	if err := s.Daily("03:30", time.UTC, "daily", func(context.Context) {}); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); err == nil {
		t.Fatal("double start")
	}
	waitFor(t, "recurring ticks", func() bool { return ticks.Load() >= 3 })
	s.Stop()
	if late.Load() != 0 {
		t.Fatal("a job overdue beyond MaxLate must be dropped")
	}
}

type memOnceStore struct {
	*gobale.MemoryStore
	mu   sync.Mutex
	seen map[string]bool
}

func (m *memOnceStore) SetOnce(_ context.Context, key string, _ time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen[key] {
		return false, nil
	}
	m.seen[key] = true
	return true, nil
}

type memLockStore struct {
	*gobale.MemoryStore
	mu    sync.Mutex
	locks map[string]bool
}

func (m *memLockStore) Acquire(_ context.Context, key string, _ time.Duration) (func(), bool, error) {
	m.mu.Lock()
	if m.locks[key] {
		m.mu.Unlock()
		return nil, false, nil
	}
	m.locks[key] = true
	m.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			delete(m.locks, key)
			m.mu.Unlock()
		})
	}, true, nil
}

func TestMultiInstanceOnceStoreRunsJobOnce(t *testing.T) {
	st := &memOnceStore{MemoryStore: gobale.NewMemoryStore(0), seen: map[string]bool{}}
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(st) })

	var runs atomic.Int32
	s1 := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	s2 := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	s1.Handle("once", func(context.Context, string) { runs.Add(1) })
	s2.Handle("once", func(context.Context, string) { runs.Add(1) })

	if _, err := s1.After(40*time.Millisecond, "once", "p1"); err != nil {
		t.Fatal(err)
	}
	// start both after scheduling so both instances load the same pending job
	if err := s1.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s1.Stop()
	if err := s2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()

	waitFor(t, "single execution", func() bool { return runs.Load() == 1 })
	time.Sleep(80 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("expected job to run once across two instances, got %d", got)
	}
}

func TestCrossInstanceCancelWithOnceStore(t *testing.T) {
	st := &memOnceStore{MemoryStore: gobale.NewMemoryStore(0), seen: map[string]bool{}}
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(st) })

	var runs atomic.Int32
	s1 := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	s2 := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	s1.Handle("cancel_me", func(context.Context, string) { runs.Add(1) })
	s2.Handle("cancel_me", func(context.Context, string) { runs.Add(1) })

	id, err := s1.After(70*time.Millisecond, "cancel_me", "x")
	if err != nil {
		t.Fatal(err)
	}
	// s2 loads the job before s1 cancels it
	if err := s2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	if err := s1.Cancel(id); err != nil {
		t.Fatal(err)
	}

	time.Sleep(140 * time.Millisecond)
	if got := runs.Load(); got != 0 {
		t.Fatalf("cancelled job ran %d time(s) on peer instance", got)
	}
}

func TestMultiInstanceLockerRunsJobOnce(t *testing.T) {
	st := &memLockStore{MemoryStore: gobale.NewMemoryStore(0), locks: map[string]bool{}}
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(st) })

	var runs atomic.Int32
	s1 := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	s2 := schedule.New(tt.Bot).Tick(10 * time.Millisecond)
	s1.Handle("lk", func(context.Context, string) { runs.Add(1) })
	s2.Handle("lk", func(context.Context, string) { runs.Add(1) })

	if _, err := s1.After(40*time.Millisecond, "lk", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := s1.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s1.Stop()
	if err := s2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()

	waitFor(t, "single locked execution", func() bool { return runs.Load() == 1 })
	time.Sleep(80 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("expected locked job to run once across two instances, got %d", got)
	}
}
