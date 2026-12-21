package gobale

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"
)

// Push feeds one update into the dispatcher (used by polling, webhooks and tests)
func (b *Bot) Push(u *Update) {
	if !b.enqueue(b.workCtx, u) {
		b.log.Warn("update dropped, bot is stopping", "update", u.UpdateID)
	}
}

// updateKey groups updates so one chat is always processed in order
func updateKey(u *Update) int64 {
	switch {
	case u.Message != nil:
		return u.Message.Chat.ID
	case u.EditedMessage != nil:
		return u.EditedMessage.Chat.ID
	case u.CallbackQuery != nil:
		if u.CallbackQuery.Message != nil {
			return u.CallbackQuery.Message.Chat.ID
		}
		return u.CallbackQuery.From.ID
	case u.PreCheckoutQuery != nil:
		return u.PreCheckoutQuery.From.ID
	}
	return 0
}

// handle runs the full pipeline for one update
func (b *Bot) handle(u *Update) {
	b.record(u)
	c := b.newCtx(u)
	var cancel context.CancelFunc
	if b.handlerTimeout > 0 {
		c.ctx, cancel = context.WithTimeout(c.ctx, b.handlerTimeout)
	} else {
		c.ctx, cancel = context.WithCancel(c.ctx)
	}
	defer cancel()

	start := time.Now()
	if b.log.Enabled(b.workCtx, slog.LevelDebug) {
		c.Log().Debug("update received", "kind", c.kind())
	}
	panicked := false
	defer func() {
		if took := time.Since(start); b.slow > 0 && took > b.slow {
			c.Log().Warn("slow handler", "kind", c.kind(), "took", took.Round(time.Millisecond), "limit", b.slow)
		}
		if r := recover(); r != nil {
			panicked = true
			err := fmt.Errorf("panic: %v", r)
			c.Log().Error("handler panic", "panic", r, "stack", string(debug.Stack()))
			b.reportError(err, c)
		}
		if c.session != nil {
			c.session.flush()
		}
		if b.obs != nil {
			if co, ok := b.obs.(ContextObserver); ok {
				co.ObserveUpdateContext(c.ctx, c.kind(), time.Since(start), panicked)
			} else {
				b.obs.ObserveUpdate(c.kind(), time.Since(start), panicked)
			}
		}
	}()
	chain := b.rt.resolve(c)
	c.log = nil // rebuild the logger now that the command is known
	c.handlers = append(b.rt.globals(), chain...)
	if len(c.handlers) == 0 {
		return
	}
	c.Next()
	// buttons stay in a waiting state until the callback is answered
	if c.Callback != nil && !c.answered {
		_ = c.Answer().Go()
	}
}

func (b *Bot) reportError(err error, c *Ctx) {
	if b.onError != nil {
		b.onError(err, c)
	}
}

// Go runs fn in a recovered goroutine
func (b *Bot) Go(fn func()) {
	b.bg.add()
	go func() {
		defer b.bg.done()
		defer func() {
			if r := recover(); r != nil {
				b.log.Error("goroutine panic", "panic", r, "stack", strings.TrimSpace(string(debug.Stack())))
			}
		}()
		fn()
	}()
}

// kind names the update type for logs
func (c *Ctx) kind() string {
	switch {
	case c.Callback != nil:
		return "callback"
	case c.Update.PreCheckoutQuery != nil:
		return "pre_checkout"
	case c.Update.EditedMessage != nil:
		return "edited_message"
	case c.Message != nil:
		return string(c.Message.Kind())
	}
	return "unknown"
}
