package gobale

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// executor runs jobs concurrently across keys and strictly in order within one key
type executor struct {
	sem   chan struct{}
	slots chan struct{}
	mu    sync.Mutex
	boxes map[int64]*mailbox
	wg    sync.WaitGroup
	log   *slog.Logger
}

type mailbox struct {
	q       []func()
	running bool
}

func newExecutor(workers, queue int, log *slog.Logger) *executor {
	return &executor{
		sem:   make(chan struct{}, workers),
		slots: make(chan struct{}, queue),
		boxes: map[int64]*mailbox{},
		log:   log,
	}
}

// submit queues fn under key, blocking when the global queue is full
func (e *executor) submit(ctx context.Context, key int64, fn func()) bool {
	select {
	case e.slots <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	e.mu.Lock()
	mb := e.boxes[key]
	if mb == nil {
		mb = &mailbox{}
		e.boxes[key] = mb
	}
	mb.q = append(mb.q, fn)
	start := !mb.running
	if start {
		mb.running = true
		e.wg.Add(1)
	}
	e.mu.Unlock()
	if start {
		go e.drain(key, mb)
	}
	return true
}

func (e *executor) drain(key int64, mb *mailbox) {
	defer e.wg.Done()
	for {
		e.mu.Lock()
		if len(mb.q) == 0 {
			mb.running = false
			delete(e.boxes, key)
			e.mu.Unlock()
			return
		}
		fn := mb.q[0]
		mb.q[0] = nil
		mb.q = mb.q[1:]
		e.mu.Unlock()

		e.sem <- struct{}{}
		e.safe(fn)
		<-e.sem
		<-e.slots
	}
}

func (e *executor) safe(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			e.log.Error("worker panic", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn()
}

// wait blocks until all queued jobs finish or the timeout passes
func (e *executor) wait(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
