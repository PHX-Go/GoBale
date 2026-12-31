package gobale

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

var rateLimitSeq, debounceSeq atomic.Uint64

// Logger logs every update with its duration
func Logger() Handler {
	return func(c *Ctx) {
		start := time.Now()
		c.Next()
		c.Log().Info("update handled", "kind", c.kind(), "took", time.Since(start).Round(time.Millisecond))
	}
}

// RateLimit allows perSecond events per user with a burst, extra updates run onLimit (or are dropped)
func RateLimit(perSecond float64, burst int, onLimit ...Handler) Handler {
	type bucket struct {
		tokens float64
		last   time.Time
	}
	var mu sync.Mutex
	buckets := map[int64]*bucket{}
	return func(c *Ctx) {
		uid := c.UserID()
		now := time.Now()
		mu.Lock()
		if len(buckets) > 4096 {
			for k, b := range buckets {
				if now.Sub(b.last) > time.Minute {
					delete(buckets, k)
				}
			}
		}
		b := buckets[uid]
		if b == nil {
			b = &bucket{tokens: float64(burst), last: now}
			buckets[uid] = b
		}
		b.tokens = min(float64(burst), b.tokens+now.Sub(b.last).Seconds()*perSecond)
		b.last = now
		allowed := b.tokens >= 1
		if allowed {
			b.tokens--
		}
		mu.Unlock()
		if allowed {
			c.Next()
			return
		}
		for _, h := range onLimit {
			h(c)
		}
		c.Abort()
	}
}

// DistributedRateLimit allows one update per cooldown for each user across all bot instances
// when Bot.Store() implements OnceStore (such as redisstore), falling back to an in-memory map otherwise.
func DistributedRateLimit(cooldown time.Duration, onLimit ...Handler) Handler {
	if cooldown <= 0 {
		cooldown = time.Second
	}
	// each limiter owns its keys; servers running the same code create limiters in the same order
	ns := fmt.Sprintf("rl:%d:%d", rateLimitSeq.Add(1), cooldown.Milliseconds())
	var mu sync.Mutex
	local := map[int64]time.Time{}
	return func(c *Ctx) {
		uid := c.UserID()
		if os, ok := c.Bot.Store().(OnceStore); ok {
			created, err := os.SetOnce(c.Context(), fmt.Sprintf("%s:%d", ns, uid), cooldown)
			if err == nil {
				if created {
					c.Next()
					return
				}
				for _, h := range onLimit {
					h(c)
				}
				c.Abort()
				return
			}
		}
		now := time.Now()
		mu.Lock()
		if len(local) > 4096 {
			for k, t := range local {
				if now.Sub(t) > cooldown {
					delete(local, k)
				}
			}
		}
		prev, seen := local[uid]
		if !seen || now.Sub(prev) >= cooldown {
			local[uid] = now
			mu.Unlock()
			c.Next()
			return
		}
		mu.Unlock()
		for _, h := range onLimit {
			h(c)
		}
		c.Abort()
	}
}

// CallbackDebounce ignores repeated taps on the same inline button by the same user within window.
// When Bot.Store() implements OnceStore (such as redisstore), debouncing also works across multiple instances.
func CallbackDebounce(window time.Duration, alert ...string) Handler {
	type clickKey struct {
		user int64
		msg  int64
		data string
	}
	if window <= 0 {
		window = time.Second
	}
	ns := fmt.Sprintf("cb:%d:%d", debounceSeq.Add(1), window.Milliseconds())
	var mu sync.Mutex
	seen := map[clickKey]time.Time{}
	answerDebounced := func(c *Ctx) {
		ans := c.Answer()
		if len(alert) > 0 && alert[0] != "" {
			ans.Text(alert[0])
		}
		_ = ans.Go()
		c.Abort()
	}
	return func(c *Ctx) {
		if c.Callback == nil {
			c.Next()
			return
		}
		var msgID int64
		if c.Message != nil {
			msgID = c.Message.MessageID
		}
		if os, ok := c.Bot.Store().(OnceStore); ok {
			key := fmt.Sprintf("%s:%d:%d:%s", ns, c.UserID(), msgID, c.Callback.Data)
			if created, err := os.SetOnce(c.Context(), key, window); err == nil {
				if !created {
					answerDebounced(c)
					return
				}
				c.Next()
				return
			}
		}
		k := clickKey{user: c.UserID(), msg: msgID, data: c.Callback.Data}
		now := time.Now()
		mu.Lock()
		if len(seen) > 4096 {
			for ok, t := range seen {
				if now.Sub(t) > window {
					delete(seen, ok)
				}
			}
		}
		prev, ok := seen[k]
		if ok && now.Sub(prev) < window {
			mu.Unlock()
			answerDebounced(c)
			return
		}
		seen[k] = now
		mu.Unlock()
		c.Next()
	}
}

// CollectMediaGroup buffers incoming album items that share a MediaGroupID for wait (default 350ms)
// and delivers them together to fn instead of invoking downstream routes once per item.
func CollectMediaGroup(wait time.Duration, fn func(*Ctx, []*Message)) Handler {
	type groupKey struct {
		chat int64
		id   string
	}
	type pendingGroup struct {
		firstCtx *Ctx
		msgs     []*Message
		timer    *time.Timer
	}
	if wait <= 0 {
		wait = 350 * time.Millisecond
	}
	var mu sync.Mutex
	groups := map[groupKey]*pendingGroup{}
	return func(c *Ctx) {
		if c.Callback != nil || c.IsEdited() || c.Message == nil || c.Message.MediaGroupID == "" {
			c.Next()
			return
		}
		k := groupKey{chat: c.ChatID(), id: c.Message.MediaGroupID}
		mu.Lock()
		if g, exists := groups[k]; exists {
			g.msgs = append(g.msgs, c.Message)
			g.timer.Reset(wait)
			mu.Unlock()
			c.Abort()
			return
		}
		g := &pendingGroup{firstCtx: c, msgs: []*Message{c.Message}}
		groups[k] = g
		c.Bot.bg.add()
		g.timer = time.AfterFunc(wait, func() {
			mu.Lock()
			cur, ok := groups[k]
			if !ok || cur != g {
				mu.Unlock()
				return
			}
			delete(groups, k)
			first, msgs := cur.firstCtx, cur.msgs
			mu.Unlock()

			runAlbum := func() {
				defer first.Bot.bg.done()
				var cancel context.CancelFunc
				if first.Bot.handlerTimeout > 0 {
					first.ctx, cancel = context.WithTimeout(first.Bot.workCtx, first.Bot.handlerTimeout)
				} else {
					first.ctx, cancel = context.WithCancel(first.Bot.workCtx)
				}
				defer cancel()
				defer func() {
					if r := recover(); r != nil {
						err := fmt.Errorf("panic: %v", r)
						first.Log().Error("media group handler panic", "panic", r, "stack", string(debug.Stack()))
						first.Bot.reportError(err, first)
					}
					if first.session != nil {
						first.session.flush()
					}
				}()
				first.session = nil
				fn(first, msgs)
			}
			if !first.Bot.exec.submit(first.Bot.workCtx, k.chat, runAlbum) {
				first.Bot.bg.done()
			}
		})
		mu.Unlock()
		c.Abort()
	}
}

// AdminsOnly lets only chat administrators through, optionally replying with msg
func AdminsOnly(msg ...string) Handler {
	return func(c *Ctx) {
		if c.IsAdmin() {
			c.Next()
			return
		}
		if len(msg) > 0 {
			reject(c, msg[0])
		}
		c.Abort()
	}
}

// OwnerOnly lets only bot owners through (see Builder.Owner)
func OwnerOnly(msg ...string) Handler {
	return func(c *Ctx) {
		if c.IsOwner() {
			c.Next()
			return
		}
		if len(msg) > 0 {
			reject(c, msg[0])
		}
		c.Abort()
	}
}

// PrivateOnly lets only private chats through
func PrivateOnly() Handler {
	return func(c *Ctx) {
		if c.IsPrivate() || c.Callback != nil && c.Message == nil {
			c.Next()
			return
		}
		c.Abort()
	}
}

// GroupOnly lets only groups and channels through
func GroupOnly() Handler {
	return func(c *Ctx) {
		if c.Message != nil && !c.IsPrivate() {
			c.Next()
			return
		}
		c.Abort()
	}
}

func reject(c *Ctx, msg string) {
	if c.Callback != nil {
		_ = c.Answer().Text(msg).Alert().Go()
		return
	}
	_, _ = c.Reply().Text(msg).Temp(8 * time.Second).Go()
}
