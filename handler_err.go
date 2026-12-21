package gobale

import (
	"errors"
	"fmt"
)

// UserError is an error whose text is meant for the user: it is shown instead of being logged as a failure
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// UserErr returns an error that is shown to the user (a reply, or an alert on button presses)
func UserErr(msg string) error { return &UserError{Msg: msg} }

// UserErrf is UserErr with formatting
func UserErrf(format string, a ...any) error { return &UserError{Msg: fmt.Sprintf(format, a...)} }

// E adapts a handler that returns an error; a non-nil error stops the chain and goes to the bot error handling.
// It works anywhere a Handler does: Do, Use and Group.
//
//	bot.On().Cmd("pay").Do(gobale.E(func(c *gobale.Ctx) error {
//		if c.ArgInt(0) <= 0 {
//			return gobale.UserErr("مبلغ نامعتبر است")
//		}
//		return charge(c)
//	}))
func E(fn func(*Ctx) error) Handler {
	return func(c *Ctx) {
		if err := fn(c); err != nil {
			c.Bot.handleErr(c, err)
			c.Abort()
		}
	}
}

// DoE finishes the route with error-returning handlers
func (r *Route) DoE(fns ...func(*Ctx) error) *On {
	hs := make([]Handler, len(fns))
	for i, f := range fns {
		hs[i] = E(f)
	}
	return r.Do(hs...)
}

// OnHandlerError replaces the default treatment of errors returned from E/DoE handlers
func (b *Builder) OnHandlerError(fn func(*Ctx, error)) *Builder {
	b.onHandlerErr = fn
	return b
}

// ErrorReply sets a generic message sent to the user when a handler fails with a non-UserError
func (b *Builder) ErrorReply(text string) *Builder {
	b.errorText = text
	return b
}

// handleErr: custom hook, else show UserErrors, else log, report and optionally apologise
func (b *Bot) handleErr(c *Ctx, err error) {
	if b.onHandlerErr != nil {
		b.onHandlerErr(c, err)
		return
	}
	var ue *UserError
	if errors.As(err, &ue) {
		c.tell(ue.Msg)
		return
	}
	if IsForbidden(err) {
		c.Log().Warn("handler error: bot cannot message this chat", "err", err)
		return
	}
	c.Log().Error("handler error", "err", err)
	b.reportError(err, c)
	if b.errorText != "" {
		c.tell(b.errorText)
	}
}

// tell shows text as an alert on button presses and as a reply otherwise
func (c *Ctx) tell(text string) {
	if c.Callback != nil {
		_ = c.Alert(text)
		return
	}
	if c.ChatID() != 0 {
		_, _ = c.Reply().Text(text).Go()
	}
}
