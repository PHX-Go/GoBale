package gobale

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

// ChatRate limits how fast messages are sent to one chat (token bucket per chat: perSecond sustained, burst at once).
// It applies to send* and edit* methods; calls over the limit wait instead of failing. Off by default.
func (b *Builder) ChatRate(perSecond float64, burst int) *Builder {
	if perSecond > 0 {
		b.chatRate = &chatLimiter{rate: perSecond, burst: max(burst, 1), m: map[string]*chatBucket{}}
	}
	return b
}

// DistributedChatRate enables per-chat rate limiting across multiple bot instances when Store implements OnceStore
// (such as redisstore), falling back to local limiting if Store does not support it or fails transiently.
func (b *Builder) DistributedChatRate(perSecond float64, burst int) *Builder {
	if perSecond > 0 {
		b.chatRate = &chatLimiter{rate: perSecond, burst: max(burst, 1), dist: true, m: map[string]*chatBucket{}}
	}
	return b
}

type chatBucket struct {
	tokens float64
	last   time.Time
}

type chatLimiter struct {
	rate   float64
	burst  int
	dist   bool
	once   OnceStore
	log    *slog.Logger
	warned atomic.Bool
	mu     sync.Mutex
	m      map[string]*chatBucket
}

var limitedMethods = map[string]bool{
	"sendMessage": true, "sendPhoto": true, "sendVideo": true, "sendAudio": true, "sendDocument": true,
	"sendVoice": true, "sendAnimation": true, "sendSticker": true, "sendLocation": true, "sendContact": true, "sendInvoice": true,
	"sendMediaGroup": true, "forwardMessage": true, "copyMessage": true,
	"editMessageText": true, "editMessageCaption": true, "editMessageReplyMarkup": true,
}

// chatKey returns the per-chat limiter key of a call, if the method is rate limited
func chatKey(method string, params map[string]any) (string, bool) {
	if !limitedMethods[method] {
		return "", false
	}
	v, ok := params["chat_id"]
	if !ok {
		return "", false
	}
	return fmt.Sprint(v), true
}

// wait reserves one slot for the chat and sleeps until it is available
func (l *chatLimiter) wait(ctx context.Context, key string) error {
	if l.once != nil {
		if ok, err := l.waitDistributed(ctx, key); ok || err != nil {
			return err
		}
	}
	l.mu.Lock()
	now := time.Now()
	b := l.m[key]
	if b == nil {
		if len(l.m) > 8192 {
			for k, o := range l.m {
				if now.Sub(o.last) > 10*time.Minute {
					delete(l.m, k)
				}
			}
		}
		b = &chatBucket{tokens: float64(l.burst), last: now}
		l.m[key] = b
	}
	b.tokens = min(float64(l.burst), b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now
	b.tokens--
	var wait time.Duration
	if b.tokens < 0 {
		wait = time.Duration(-b.tokens / l.rate * float64(time.Second))
	}
	l.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *chatLimiter) waitDistributed(ctx context.Context, key string) (bool, error) {
	interval := max(time.Duration(float64(time.Second)/l.rate), time.Millisecond)
	window := max(time.Duration(float64(l.burst)/l.rate*float64(time.Second)), time.Millisecond)
	jitterMax := int64(max(interval/2, time.Millisecond)) + 1
	for {
		for slot := 0; slot < l.burst; slot++ {
			created, err := l.once.SetOnce(ctx, fmt.Sprintf("chatrate:%s:%d", key, slot), window)
			if err != nil {
				if l.warned.CompareAndSwap(false, true) && l.log != nil {
					l.log.Warn("distributed chat rate limiter failed, falling back to local limiter", "err", err)
				}
				return false, nil // fall back to local limiter
			}
			if created {
				return true, nil
			}
		}
		sleep := interval + time.Duration(rand.Int64N(jitterMax))
		t := time.NewTimer(sleep)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return false, ctx.Err()
		}
	}
}
