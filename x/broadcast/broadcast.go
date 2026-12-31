// Package broadcast sends one message to many users through an outbox queue, with progress, blocked-user tracking and resume
package broadcast

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"slices"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/x/outbox"
)

// ErrRunning is returned when a campaign with the same id is already executing
var ErrRunning = errors.New("broadcast: campaign is already running")

// Source provides recipients and learns who is unreachable; users.Registry satisfies it
type Source interface {
	IDs(ctx context.Context) ([]int64, error)
	MarkBlocked(ctx context.Context, id int64, blocked bool) error
}

// Report summarizes a campaign
type Report struct {
	ID      string
	Total   int // recipients in this run
	Sent    int
	Blocked int
	Failed  int
	Resumed int // recipients skipped because an earlier run already handled them
	Started time.Time
	Took    time.Duration
	Done    bool
}

// Broadcast runs campaigns
type Broadcast struct {
	bot      *gobale.Bot
	q        *outbox.Queue
	src      Source
	store    gobale.Store
	ns       int64
	progress func(Report)
	every    int
	lockTTL  time.Duration

	activeMu sync.Mutex
	active   map[string]bool
}

// New creates a broadcaster; the queue must be started by the caller
func New(bot *gobale.Bot, q *outbox.Queue, src Source) *Broadcast {
	return &Broadcast{
		bot:     bot,
		q:       q,
		src:     src,
		store:   bot.Store(),
		ns:      gobale.Namespace(5),
		every:   50,
		lockTTL: 10 * time.Minute,
		active:  map[string]bool{},
	}
}

// OnProgress sets a callback invoked every 50 finished recipients and at the end
func (b *Broadcast) OnProgress(fn func(Report)) *Broadcast { b.progress = fn; return b }

// LockTTL sets the distributed lock lease duration held while a campaign runs (default 10m)
func (b *Broadcast) LockTTL(d time.Duration) *Broadcast {
	if d > 0 {
		b.lockTTL = d
	}
	return b
}

func (b *Broadcast) key(id string) gobale.SessionKey {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return gobale.SessionKey{Chat: b.ns, User: int64(h.Sum64() >> 1)}
}

// Reset forgets the resume point of a campaign id so it can be sent again
func (b *Broadcast) Reset(ctx context.Context, id string) error {
	return b.store.Delete(ctx, b.key(id))
}

// Run sends to every reachable user. Use a new id per campaign: running the same id again continues after the last
// confirmed recipient (users in flight when a run was interrupted may receive the message twice).
func (b *Broadcast) Run(ctx context.Context, id string, build func(*gobale.SendChain) *gobale.SendChain) (*Report, error) {
	b.activeMu.Lock()
	if b.active[id] {
		b.activeMu.Unlock()
		return nil, ErrRunning
	}
	b.active[id] = true
	b.activeMu.Unlock()
	defer func() {
		b.activeMu.Lock()
		delete(b.active, id)
		b.activeMu.Unlock()
	}()

	if lk, ok := b.store.(gobale.Locker); ok {
		ttl := b.lockTTL
		if ttl <= 0 {
			ttl = 10 * time.Minute
		}
		unlock, locked, err := lk.Acquire(ctx, "broadcast:"+id, ttl)
		if err != nil {
			return nil, err
		}
		if !locked {
			return nil, ErrRunning
		}
		defer unlock()
	}

	ids, err := b.src.IDs(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.IsSorted(ids) {
		ids = slices.Clone(ids)
		slices.Sort(ids)
	}
	var cursor int64
	if d, err := b.store.Load(ctx, b.key(id)); err == nil && d != nil {
		switch v := d.Data["cursor"].(type) {
		case float64:
			cursor = int64(v)
		case int64:
			cursor = v
		case json.Number:
			cursor, _ = v.Int64()
		}
	}
	var rem []int64
	for _, u := range ids {
		if u > cursor {
			rem = append(rem, u)
		}
	}
	rep := &Report{ID: id, Total: len(rem), Resumed: len(ids) - len(rem), Started: time.Now()}
	if len(rem) == 0 {
		rep.Done = true
		return rep, nil
	}

	var mu sync.Mutex
	finished := make([]bool, len(rem))
	prefix, saved := 0, 0
	wg := sync.WaitGroup{}
	persist := func(force bool) {
		if prefix == saved || (!force && prefix-saved < b.every) {
			return
		}
		saved = prefix
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = b.store.Save(sctx, b.key(id), &gobale.SessionData{Data: map[string]any{"cursor": rem[prefix-1]}})
		cancel()
	}
	snapshot := func() Report { r := *rep; r.Took = time.Since(rep.Started); return r }
	sender := b.q.Bale(b.bot)
	var enqueueErr error
	for i, uid := range rem {
		i, uid := i, uid
		wg.Add(1)
		err := sender.SendWait(ctx, uid, build, func(r outbox.Result) {
			mu.Lock()
			switch {
			case r.Err == nil:
				rep.Sent++
			case r.Verdict == outbox.Drop:
				rep.Blocked++
			default:
				rep.Failed++
			}
			finished[i] = true
			for prefix < len(finished) && finished[prefix] {
				prefix++
			}
			persist(false)
			cb, n := b.progress, rep.Sent+rep.Blocked+rep.Failed
			var snap Report
			if cb != nil && n%b.every == 0 {
				snap = snapshot()
			}
			mu.Unlock()
			if r.Verdict == outbox.Drop && r.Err != nil {
				bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = b.src.MarkBlocked(bctx, uid, true)
				cancel()
			}
			if cb != nil && n%b.every == 0 {
				cb(snap)
			}
			wg.Done()
		})
		if err != nil {
			wg.Done()
			enqueueErr = err
			break
		}
	}
	waited := make(chan struct{})
	go func() { wg.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-ctx.Done():
		enqueueErr = ctx.Err()
	}
	mu.Lock()
	persist(true)
	rep.Done = enqueueErr == nil
	rep.Took = time.Since(rep.Started)
	out := *rep
	mu.Unlock()
	if b.progress != nil {
		b.progress(out)
	}
	return &out, enqueueErr
}
