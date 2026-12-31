// Package outbox is a rate-limited sending queue with retries and unreachable-user detection, for Bale and Safir
package outbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Verdict tells the queue what to do with a failed job
type Verdict int

const (
	// Retry runs the job again after a backoff
	Retry Verdict = iota
	// Drop marks the recipient as permanently unreachable (blocked the bot, not a Bale user)
	Drop
	// Fail gives up: the job itself is wrong
	Fail
)

// Queue errors
var (
	ErrFull    = errors.New("outbox: queue is full")
	ErrStopped = errors.New("outbox: queue is stopped")
	// ErrJobPanic wraps a panic inside a job; it is never retried
	ErrJobPanic = errors.New("outbox: job panicked")
)

// Result describes how a job ended
type Result struct {
	Name     string
	Key      any
	Err      error
	Attempts int
	Verdict  Verdict
}

// OK reports a delivered job
func (r Result) OK() bool { return r.Err == nil }

// Job is one unit of work; Done (optional) is called once when it ends
type Job struct {
	Name string
	Key  any
	Run  func(ctx context.Context) error
	Done func(Result)
}

type item struct {
	job      Job
	attempts int
}

// Stats counts what happened since the queue started
type Stats struct {
	Queued, Sent, Failed, Dropped, Retries int64
}

// Queue runs jobs at a limited rate with a worker pool
type Queue struct {
	rate     float64
	workers  int
	retries  int
	buf      int
	classify func(error) Verdict
	hooks    []func(Result)

	ch     chan *item
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	stopped bool
	pending int
	idle    []chan struct{}
	next    time.Time

	sent, failed, dropped, retried atomic.Int64
}

// New creates a queue (25 jobs/s, 4 workers, 3 retries, buffer 10000)
func New() *Queue {
	return &Queue{rate: 25, workers: 4, retries: 3, buf: 10000, classify: DefaultClassify}
}

// Rate limits started jobs per second (0 disables the limit)
func (q *Queue) Rate(perSecond float64) *Queue { q.rate = perSecond; return q }

// Workers sets concurrency
func (q *Queue) Workers(n int) *Queue { q.workers = max(1, n); return q }

// Retries sets attempts after the first failure
func (q *Queue) Retries(n int) *Queue { q.retries = max(0, n); return q }

// Buffer sets how many jobs may wait
func (q *Queue) Buffer(n int) *Queue { q.buf = max(1, n); return q }

// Classify replaces the error classifier
func (q *Queue) Classify(fn func(error) Verdict) *Queue { q.classify = fn; return q }

// OnResult adds a hook called for every finished job
func (q *Queue) OnResult(fn func(Result)) *Queue { q.hooks = append(q.hooks, fn); return q }

// Start launches the workers; stop the queue with Stop
func (q *Queue) Start(ctx context.Context) *Queue {
	q.ch = make(chan *item, q.buf)
	q.ctx, q.cancel = context.WithCancel(ctx)
	for i := 0; i < q.workers; i++ {
		go q.worker()
	}
	return q
}

func (q *Queue) accept() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped || q.ch == nil {
		return ErrStopped
	}
	q.pending++
	return nil
}

func (q *Queue) finished() {
	q.mu.Lock()
	q.pending--
	if q.pending == 0 {
		for _, w := range q.idle {
			close(w)
		}
		q.idle = nil
	}
	q.mu.Unlock()
}

// Do queues a job without blocking; ErrFull means the buffer is full
func (q *Queue) Do(j Job) error {
	if err := q.accept(); err != nil {
		return err
	}
	select {
	case q.ch <- &item{job: j}:
		return nil
	default:
		q.finished()
		return ErrFull
	}
}

// DoWait queues a job and waits for room
func (q *Queue) DoWait(ctx context.Context, j Job) error {
	if err := q.accept(); err != nil {
		return err
	}
	select {
	case q.ch <- &item{job: j}:
		return nil
	case <-ctx.Done():
		q.finished()
		return ctx.Err()
	case <-q.ctx.Done():
		q.finished()
		return ErrStopped
	}
}

func (q *Queue) throttle() error {
	if q.rate <= 0 {
		return nil
	}
	q.mu.Lock()
	now := time.Now()
	if q.next.Before(now) {
		q.next = now
	}
	at := q.next
	q.next = q.next.Add(time.Duration(float64(time.Second) / q.rate))
	q.mu.Unlock()
	if d := time.Until(at); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-q.ctx.Done():
			return q.ctx.Err()
		}
	}
	return nil
}

func (q *Queue) worker() {
	for {
		select {
		case <-q.ctx.Done():
			return
		case it := <-q.ch:
			q.run(it)
		}
	}
}

func (q *Queue) run(it *item) {
	if err := q.throttle(); err != nil {
		q.end(it, Result{Name: it.job.Name, Key: it.job.Key, Err: err, Attempts: it.attempts, Verdict: Fail})
		return
	}
	it.attempts++
	err := q.safeRun(it.job)
	if err == nil {
		q.end(it, Result{Name: it.job.Name, Key: it.job.Key, Attempts: it.attempts})
		return
	}
	v := q.classify(err)
	if v == Retry && it.attempts <= q.retries && q.ctx.Err() == nil {
		q.retried.Add(1)
		wait := min(500*time.Millisecond<<(it.attempts-1), 30*time.Second)
		if ae, ok := gobale.IsAPIError(err); ok && ae.RetryAfter > 0 {
			wait = time.Duration(ae.RetryAfter) * time.Second
		}
		time.AfterFunc(wait, func() {
			select {
			case q.ch <- it:
			case <-q.ctx.Done():
				q.end(it, Result{Name: it.job.Name, Key: it.job.Key, Err: err, Attempts: it.attempts, Verdict: Fail})
			}
		})
		return
	}
	if v == Retry {
		v = Fail
	}
	q.end(it, Result{Name: it.job.Name, Key: it.job.Key, Err: err, Attempts: it.attempts, Verdict: v})
}

func (q *Queue) safeRun(j Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = ErrJobPanic
		}
	}()
	return j.Run(q.ctx)
}

func (q *Queue) end(it *item, r Result) {
	switch {
	case r.Err == nil:
		q.sent.Add(1)
	case r.Verdict == Drop:
		q.dropped.Add(1)
	default:
		q.failed.Add(1)
	}
	for _, h := range q.hooks {
		h(r)
	}
	if it.job.Done != nil {
		it.job.Done(r)
	}
	q.finished()
}

// Stats returns counters and the number of unfinished jobs
func (q *Queue) Stats() Stats {
	q.mu.Lock()
	p := q.pending
	q.mu.Unlock()
	return Stats{Queued: int64(p), Sent: q.sent.Load(), Failed: q.failed.Load(), Dropped: q.dropped.Load(), Retries: q.retried.Load()}
}

// Stop refuses new jobs, waits up to timeout for the rest and then stops the workers; it reports whether everything finished
func (q *Queue) Stop(timeout time.Duration) bool {
	q.mu.Lock()
	q.stopped = true
	var ch chan struct{}
	if q.pending > 0 {
		ch = make(chan struct{})
		q.idle = append(q.idle, ch)
	}
	q.mu.Unlock()
	ok := true
	if ch != nil {
		select {
		case <-ch:
		case <-time.After(timeout):
			ok = false
		}
	}
	if q.cancel != nil {
		q.cancel()
	}
	return ok
}

// DefaultClassify understands Bale API errors and Safir error codes
func DefaultClassify(err error) Verdict {
	switch {
	case err == nil:
		return Fail
	case errors.Is(err, ErrJobPanic), errors.Is(err, context.Canceled):
		return Fail
	case neverSent(err):
		return Retry
	case errors.Is(err, context.DeadlineExceeded):
		return Fail // the request may have reached Bale, retrying could send it twice
	case errors.Is(err, gobale.ErrCircuitOpen):
		return Retry
	case gobale.IsForbidden(err):
		return Drop
	case gobale.IsSafirCode(err, gobale.SafirNotBaleUser), gobale.IsSafirCode(err, gobale.SafirInvalidPhone):
		return Drop
	case gobale.IsSafirCode(err, gobale.SafirRateLimit), gobale.IsSafirCode(err, gobale.SafirInternal):
		return Retry
	}
	if ae, ok := gobale.IsAPIError(err); ok {
		if ae.Code == 429 || ae.Code >= 500 {
			return Retry
		}
		return Fail
	}
	for _, bad := range []error{gobale.ErrEmptyMessage, gobale.ErrNoChat, gobale.ErrCallbackDataTooLong, gobale.ErrConflictingContent,
		gobale.ErrConflictingKeyboards, gobale.ErrInvalidButton, gobale.ErrFileTooLarge, gobale.ErrCaptionTooLong, gobale.ErrInvalidPhone, gobale.ErrReaderConsumed} {
		if errors.Is(err, bad) {
			return Fail
		}
	}
	return Retry // network trouble
}

// neverSent reports a failure while connecting, before anything left this machine
func neverSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// ---- Bale sender ----

// Sender queues Bale messages
type Sender struct {
	q   *Queue
	bot *gobale.Bot
}

// Bale returns a sender for bot messages; the job key is the chat id
func (q *Queue) Bale(bot *gobale.Bot) *Sender { return &Sender{q: q, bot: bot} }

// Send queues a message built by build; it returns immediately (ErrFull when the buffer is full)
func (s *Sender) Send(chat int64, build func(*gobale.SendChain) *gobale.SendChain, done ...func(Result)) error {
	job := Job{Name: "bale.send", Key: chat, Run: func(ctx context.Context) error {
		_, err := build(s.bot.Send(chat).Context(ctx)).Go()
		return err
	}}
	if len(done) > 0 {
		job.Done = done[0]
	}
	return s.q.Do(job)
}

// SendWait is Send that waits for room in the buffer
func (s *Sender) SendWait(ctx context.Context, chat int64, build func(*gobale.SendChain) *gobale.SendChain, done func(Result)) error {
	return s.q.DoWait(ctx, Job{Name: "bale.send", Key: chat, Done: done, Run: func(c context.Context) error {
		_, err := build(s.bot.Send(chat).Context(c)).Go()
		return err
	}})
}

// Text queues plain text
func (s *Sender) Text(chat int64, text string) error {
	return s.Send(chat, func(c *gobale.SendChain) *gobale.SendChain { return c.Text(text) })
}

// OnBlocked calls fn when a chat turns out to be unreachable (the user blocked the bot)
func (s *Sender) OnBlocked(fn func(chat int64)) *Sender {
	s.q.OnResult(func(r Result) {
		if id, ok := r.Key.(int64); ok && r.Name == "bale.send" && r.Verdict == Drop && r.Err != nil {
			fn(id)
		}
	})
	return s
}

// ---- Safir sender ----

// SafirSender queues Safir messages; the job key is the phone number
type SafirSender struct {
	q *Queue
	s *gobale.Safir
}

// Safir returns a sender for Safir messages
func (q *Queue) Safir(s *gobale.Safir) *SafirSender { return &SafirSender{q: q, s: s} }

func randomID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Send queues a Safir message built by build; retries reuse one request id so Safir deduplicates them
func (ss *SafirSender) Send(phone string, build func(*gobale.SafirMsg) *gobale.SafirMsg, done ...func(Result)) error {
	rid := randomID()
	job := Job{Name: "safir.send", Key: phone, Run: func(ctx context.Context) error {
		_, err := build(ss.s.To(phone).Context(ctx)).RequestID(rid).Go()
		return err
	}}
	if len(done) > 0 {
		job.Done = done[0]
	}
	return ss.q.Do(job)
}

// Text queues a plain Safir text
func (ss *SafirSender) Text(phone, text string) error {
	return ss.Send(phone, func(m *gobale.SafirMsg) *gobale.SafirMsg { return m.Text(text) })
}

// OTP queues a one-time password
func (ss *SafirSender) OTP(phone, code string) error {
	return ss.Send(phone, func(m *gobale.SafirMsg) *gobale.SafirMsg { return m.OTP(code) })
}
