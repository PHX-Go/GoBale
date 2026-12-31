// Package schedule runs delayed jobs that survive restarts (At/After) and code-defined repeating jobs (Every/Daily)
package schedule

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Scheduler fires jobs; one-shot jobs are kept in the bot Store under a reserved namespace
type Scheduler struct {
	bot    *gobale.Bot
	store  gobale.Store
	ns     int64
	tick   time.Duration
	maxLat time.Duration

	mu       sync.Mutex
	handlers map[string]func(ctx context.Context, payload string)
	pending  map[int64]*oneShot
	recur    []*recurring
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	running  bool
}

type oneShot struct {
	id      int64
	at      time.Time
	nextTry time.Time
	name    string
	payload string
}

type recurring struct {
	name     string
	daily    bool
	interval time.Duration
	next     func(after time.Time) time.Time
	fn       func(ctx context.Context)
	at       time.Time
}

// New creates a scheduler on the bot Store
func New(bot *gobale.Bot) *Scheduler {
	return &Scheduler{bot: bot, store: bot.Store(), ns: gobale.Namespace(3), tick: 250 * time.Millisecond, maxLat: 24 * time.Hour,
		handlers: map[string]func(context.Context, string){}, pending: map[int64]*oneShot{}}
}

// Tick sets the clock resolution (default 250ms)
func (s *Scheduler) Tick(d time.Duration) *Scheduler {
	if d > 0 {
		s.tick = d
	}
	return s
}

// MaxLate drops persisted jobs that are overdue by more than d after a restart (default 24h)
func (s *Scheduler) MaxLate(d time.Duration) *Scheduler { s.maxLat = d; return s }

// Handle registers the function that runs one-shot jobs of a given name; call it before Start
func (s *Scheduler) Handle(name string, fn func(ctx context.Context, payload string)) *Scheduler {
	s.mu.Lock()
	s.handlers[name] = fn
	s.mu.Unlock()
	return s
}

func newID() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int64(binary.BigEndian.Uint64(b[:]) >> 2)
}

// At schedules a persisted job and returns its id
func (s *Scheduler) At(t time.Time, name, payload string) (int64, error) {
	s.mu.Lock()
	_, ok := s.handlers[name]
	s.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("schedule: no handler registered for %q", name)
	}
	j := &oneShot{id: newID(), at: t, name: name, payload: payload}
	err := s.store.Save(context.Background(), gobale.SessionKey{Chat: s.ns, User: j.id}, &gobale.SessionData{State: name,
		Data: map[string]any{"p": payload, "at": t.UnixMilli()}})
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	s.pending[j.id] = j
	s.mu.Unlock()
	return j.id, nil
}

// After schedules a persisted job after a delay
func (s *Scheduler) After(d time.Duration, name, payload string) (int64, error) {
	return s.At(time.Now().Add(d), name, payload)
}

// Cancel removes a persisted job that has not run yet
func (s *Scheduler) Cancel(id int64) error {
	s.mu.Lock()
	delete(s.pending, id)
	s.mu.Unlock()
	return s.store.Delete(context.Background(), gobale.SessionKey{Chat: s.ns, User: id})
}

// Pending returns the number of waiting one-shot jobs
func (s *Scheduler) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

// Every runs fn at a fixed interval (not persisted, define it in code at startup)
func (s *Scheduler) Every(d time.Duration, name string, fn func(ctx context.Context)) *Scheduler {
	s.mu.Lock()
	s.recur = append(s.recur, &recurring{
		name:     name,
		interval: d,
		fn:       fn,
		at:       time.Now().Add(d),
		next:     func(after time.Time) time.Time { return after.Add(d) },
	})
	s.mu.Unlock()
	return s
}

// Daily runs fn every day at "HH:MM" in loc (nil means local time)
func (s *Scheduler) Daily(hhmm string, loc *time.Location, name string, fn func(ctx context.Context)) error {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return fmt.Errorf("schedule: Daily expects HH:MM, got %q", hhmm)
	}
	if loc == nil {
		loc = time.Local
	}
	next := func(after time.Time) time.Time {
		a := after.In(loc)
		c := time.Date(a.Year(), a.Month(), a.Day(), t.Hour(), t.Minute(), 0, 0, loc)
		if !c.After(a) {
			c = c.AddDate(0, 0, 1)
		}
		return c
	}
	s.mu.Lock()
	s.recur = append(s.recur, &recurring{name: name, daily: true, fn: fn, next: next, at: next(time.Now())})
	s.mu.Unlock()
	return nil
}

// Attach starts the scheduler with the bot and stops it on shutdown
func (s *Scheduler) Attach() *Scheduler {
	s.bot.On().Start().Do(func(b *gobale.Bot) {
		if err := s.Start(context.Background()); err != nil {
			b.Logger().Error("scheduler start failed", "err", err)
		}
	})
	s.bot.On().Stop().Do(func(*gobale.Bot) { s.Stop() })
	return s
}

func toMillis(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// Start loads persisted jobs and runs the clock until Stop or ctx ends
func (s *Scheduler) Start(ctx context.Context) error {
	rctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		cancel()
		return errors.New("schedule: already running")
	}
	s.running = true
	s.cancel = cancel
	s.mu.Unlock()

	if l, ok := s.store.(gobale.Lister); ok {
		ids, err := l.List(ctx, s.ns)
		if err != nil {
			cancel()
			s.mu.Lock()
			s.running = false
			s.cancel = nil
			s.mu.Unlock()
			return err
		}
		for _, id := range ids {
			d, err := s.store.Load(ctx, gobale.SessionKey{Chat: s.ns, User: id})
			if err != nil || d == nil {
				continue
			}
			p, _ := d.Data["p"].(string)
			j := &oneShot{id: id, at: time.UnixMilli(toMillis(d.Data["at"])), name: d.State, payload: p}
			s.mu.Lock()
			if _, exists := s.pending[id]; !exists {
				s.pending[id] = j
			}
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	stillRunning := s.running
	if stillRunning {
		s.wg.Add(1)
	}
	s.mu.Unlock()
	if stillRunning {
		go s.loop(rctx)
	}
	return nil
}

// Stop ends the clock and waits for running jobs
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.running = false
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

func (s *Scheduler) loop(ctx context.Context) {
	defer s.wg.Done()
	t := time.NewTicker(s.tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.fire(ctx, now)
		}
	}
}

func (s *Scheduler) claimOneShot(ctx context.Context, j *oneShot) (shouldRun bool, retry bool) {
	key := gobale.SessionKey{Chat: s.ns, User: j.id}
	idStr := strconv.FormatInt(j.id, 10)

	if os, ok := s.store.(gobale.OnceStore); ok {
		d, err := s.store.Load(ctx, key)
		if err != nil {
			s.bot.Logger().Warn("scheduled job load failed, will retry", "job", j.name, "id", idStr, "err", err)
			return false, true
		}
		if d == nil {
			return false, false // cancelled or already processed on another instance
		}
		ttl := s.maxLat + time.Hour
		if ttl < time.Hour {
			ttl = 24 * time.Hour
		}
		created, err := os.SetOnce(ctx, "sched:job:"+idStr, ttl)
		if err != nil {
			s.bot.Logger().Warn("scheduled job claim failed, will retry", "job", j.name, "id", idStr, "err", err)
			return false, true
		}
		if !created {
			return false, false // another instance already claimed this job
		}
		_ = s.store.Delete(ctx, key)
		return true, false
	}

	if lk, ok := s.store.(gobale.Locker); ok {
		unlock, locked, err := lk.Acquire(ctx, "sched:lock:"+idStr, 30*time.Second)
		if err != nil {
			s.bot.Logger().Warn("scheduled job lock failed, will retry", "job", j.name, "id", idStr, "err", err)
			return false, true
		}
		if !locked {
			return false, false
		}
		defer unlock()
		d, err := s.store.Load(ctx, key)
		if err != nil {
			s.bot.Logger().Warn("scheduled job load failed, will retry", "job", j.name, "id", idStr, "err", err)
			return false, true
		}
		if d == nil {
			return false, false
		}
		if err := s.store.Delete(ctx, key); err != nil {
			s.bot.Logger().Warn("scheduled job delete failed, will retry", "job", j.name, "id", idStr, "err", err)
			return false, true
		}
		return true, false
	}

	_ = s.store.Delete(ctx, key)
	return true, false
}

func (s *Scheduler) claimRecurring(ctx context.Context, r *recurring, dueAt time.Time) bool {
	os, ok := s.store.(gobale.OnceStore)
	if !ok {
		return true
	}
	var slotKey string
	var ttl time.Duration
	switch {
	case r.daily:
		slotKey = "sched:daily:" + r.name + ":" + dueAt.UTC().Format("200601021504")
		ttl = 12 * time.Hour
	case r.interval >= time.Second:
		bucket := dueAt.Unix() / int64(r.interval/time.Second)
		slotKey = "sched:every:" + r.name + ":" + strconv.FormatInt(bucket, 10)
		ttl = min(max(r.interval, time.Second), 24*time.Hour)
	default:
		return true
	}
	created, err := os.SetOnce(ctx, slotKey, ttl)
	if err != nil {
		s.bot.Logger().Warn("recurring job claim failed, running locally", "job", r.name, "err", err)
		return true
	}
	return created
}

type dueRecurring struct {
	r     *recurring
	dueAt time.Time
}

func (s *Scheduler) fire(ctx context.Context, now time.Time) {
	var due []*oneShot
	var rec []dueRecurring
	s.mu.Lock()
	for id, j := range s.pending {
		ready := j.at
		if !j.nextTry.IsZero() {
			ready = j.nextTry
		}
		if !ready.After(now) {
			due = append(due, j)
			delete(s.pending, id)
		}
	}
	for _, r := range s.recur {
		if !r.at.After(now) {
			rec = append(rec, dueRecurring{r: r, dueAt: r.at})
			r.at = r.next(now)
		}
	}
	s.mu.Unlock()
	for _, j := range due {
		j := j
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		shouldRun, retry := s.claimOneShot(cctx, j)
		cancel()
		if retry {
			j.nextTry = now.Add(max(s.tick, time.Second))
			s.mu.Lock()
			if s.running {
				s.pending[j.id] = j
			}
			s.mu.Unlock()
			continue
		}
		if !shouldRun {
			continue
		}
		if now.Sub(j.at) > s.maxLat {
			s.bot.Logger().Warn("dropping overdue scheduled job", "job", j.name, "late", now.Sub(j.at).Round(time.Second))
			continue
		}
		s.mu.Lock()
		h := s.handlers[j.name]
		s.mu.Unlock()
		if h == nil {
			s.bot.Logger().Error("scheduled job has no handler", "job", j.name, "id", strconv.FormatInt(j.id, 10))
			continue
		}
		s.run(ctx, j.name, func() { h(ctx, j.payload) })
	}
	for _, dr := range rec {
		dr := dr
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		ok := s.claimRecurring(cctx, dr.r, dr.dueAt)
		cancel()
		if !ok {
			continue
		}
		s.run(ctx, dr.r.name, func() { dr.r.fn(ctx) })
	}
}

func (s *Scheduler) run(_ context.Context, name string, fn func()) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				s.bot.Logger().Error("scheduled job panicked", "job", name, "panic", r)
			}
		}()
		fn()
	}()
}
