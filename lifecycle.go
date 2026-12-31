package gobale

import (
	"context"
	"sync"
	"time"
)

// tracker counts background jobs so shutdown can wait for them
type tracker struct {
	mu      sync.Mutex
	n       int
	waiters []chan struct{}
}

func (t *tracker) add() {
	t.mu.Lock()
	t.n++
	t.mu.Unlock()
}

func (t *tracker) done() {
	t.mu.Lock()
	t.n--
	if t.n == 0 {
		for _, w := range t.waiters {
			close(w)
		}
		t.waiters = nil
	}
	t.mu.Unlock()
}

// wait blocks until the counter is zero or the deadline passes
func (t *tracker) wait(deadline time.Time) bool {
	t.mu.Lock()
	if t.n == 0 {
		t.mu.Unlock()
		return true
	}
	ch := make(chan struct{})
	t.waiters = append(t.waiters, ch)
	t.mu.Unlock()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}

// timerSet tracks delayed actions (Temp deletions) so shutdown can flush them instead of losing them
type timerSet struct {
	mu     sync.Mutex
	next   uint64
	closed bool
	m      map[uint64]*pendingTimer
}

type pendingTimer struct {
	t  *time.Timer
	fn func()
}

// after runs fn once after d; actions still pending at shutdown are flushed or dropped
func (b *Bot) after(d time.Duration, fn func()) {
	ts := b.timers
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		return
	}
	id := ts.next
	ts.next++
	pt := &pendingTimer{fn: fn}
	pt.t = time.AfterFunc(d, func() {
		ts.mu.Lock()
		_, live := ts.m[id]
		delete(ts.m, id)
		ts.mu.Unlock()
		if live {
			b.runSafe(fn)
		}
	})
	ts.m[id] = pt
	ts.mu.Unlock()
}

// flushTimers stops every pending timer and, unless keepTemp is set, runs its action right away
func (b *Bot) flushTimers(deadline time.Time) {
	ts := b.timers
	ts.mu.Lock()
	ts.closed = true
	pending := make([]*pendingTimer, 0, len(ts.m))
	for id, pt := range ts.m {
		pt.t.Stop()
		pending = append(pending, pt)
		delete(ts.m, id)
	}
	ts.mu.Unlock()
	if len(pending) == 0 || b.keepTemp {
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, pt := range pending {
		wg.Add(1)
		sem <- struct{}{}
		go func(fn func()) {
			defer wg.Done()
			defer func() { <-sem }()
			b.runSafe(fn)
		}(pt.fn)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Until(deadline)):
		b.log.Warn("temp message cleanup timed out", "pending", len(pending))
	}
}

func (b *Bot) runSafe(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("background action panic", "panic", r)
		}
	}()
	fn()
}

// dedupe remembers recent update ids so webhook retries are not processed twice
type dedupe struct {
	mu   sync.Mutex
	ids  map[int64]struct{}
	ring []int64
	pos  int
}

func newDedupe(n int) *dedupe {
	return &dedupe{ids: make(map[int64]struct{}, n), ring: make([]int64, n)}
}

// reserve returns false when the id was already accepted; id 0 is never deduplicated
func (d *dedupe) reserve(id int64) bool {
	if id == 0 {
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.ids[id]; ok {
		return false
	}
	if old := d.ring[d.pos]; old != 0 {
		delete(d.ids, old)
	}
	d.ring[d.pos] = id
	d.pos = (d.pos + 1) % len(d.ring)
	d.ids[id] = struct{}{}
	return true
}

// release forgets an id whose processing could not be queued, so a redelivery is accepted
func (d *dedupe) release(id int64) {
	if id == 0 {
		return
	}
	d.mu.Lock()
	delete(d.ids, id)
	d.mu.Unlock()
}

// enqueue schedules an update; false means it was refused (shutting down or queue wait expired)
func (b *Bot) enqueue(ctx context.Context, u *Update) bool {
	return b.enqueueDone(ctx, u, nil)
}

// enqueueDone is enqueue with a callback that runs once the update has been handled (or was a duplicate)
func (b *Bot) enqueueDone(ctx context.Context, u *Update, done func()) bool {
	if b.closing.Load() {
		return false
	}
	if !b.seen.reserve(u.UpdateID) {
		b.log.Debug("duplicate update skipped", "update", u.UpdateID)
		if done != nil {
			done()
		}
		return true
	}
	job := func() {
		if done != nil {
			defer done()
		}
		b.handle(u)
	}
	if !b.exec.submit(ctx, updateKey(u), job) {
		b.seen.release(u.UpdateID)
		return false
	}
	return true
}

// shutdown drains work, acknowledges polled updates, runs stop hooks and releases resources; it runs once
func (b *Bot) shutdown(ack func(ctx context.Context)) {
	b.shutdownOnce.Do(func() {
		began := time.Now()
		deadline := began.Add(b.shutdownTimeout)
		b.closing.Store(true)
		b.log.Info("bot stopping", "timeout", b.shutdownTimeout)

		drained := b.exec.wait(time.Until(deadline)) && b.bg.wait(deadline)
		if !drained {
			b.log.Warn("shutdown timeout: some handlers are still running and will be cancelled")
		}
		if ack != nil {
			if drained {
				actx, cancel := context.WithTimeout(b.workCtx, 5*time.Second)
				ack(actx)
				cancel()
			} else {
				b.log.Warn("updates not acknowledged, Bale will redeliver them after restart")
			}
		}
		b.hookMu.Lock()
		hooks := append([]func(*Bot){}, b.stopHooks...)
		b.hookMu.Unlock()
		for _, h := range hooks {
			h := h
			b.runSafe(func() { h(b) })
		}
		b.flushTimers(time.Now().Add(5 * time.Second))
		b.cancelWork()
		b.closeResources()
		b.log.Info("bot stopped", "took", time.Since(began).Round(time.Millisecond))
	})
}

// closeResources closes idle HTTP connections and the session store
func (b *Bot) closeResources() {
	if b.tr.hc != nil {
		b.tr.hc.CloseIdleConnections()
	}
	if b.safir != nil && b.safir.hc != nil {
		b.safir.hc.CloseIdleConnections()
	}
	if b.rec != nil {
		_ = b.rec.Close()
	}
	if c, ok := b.store.(interface{ Close() error }); ok {
		if err := c.Close(); err != nil {
			b.log.Warn("closing session store failed", "err", err)
		}
	}
}
