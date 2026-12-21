package gobale

import (
	"context"
	"encoding/json"
)

// Call is a typed Bale API request finished with Go()
type Call[T any] struct {
	b        *Bot
	ctx      context.Context
	method   string
	params   map[string]any
	business bool
	err      error // validation error reported by Go() without touching the network
}

func newCall[T any](b *Bot, method string) *Call[T] {
	return &Call[T]{b: b, ctx: b.workCtx, method: method, params: map[string]any{}}
}

// Param sets a raw request parameter, nil values are ignored
func (c *Call[T]) Param(key string, val any) *Call[T] {
	if val != nil {
		c.params[key] = val
	}
	return c
}

// Context overrides the request context
func (c *Call[T]) Context(ctx context.Context) *Call[T] {
	if ctx != nil {
		c.ctx = ctx
	}
	return c
}

// Business routes the call through the business API
func (c *Call[T]) Business() *Call[T] {
	c.business = true
	return c
}

// Go executes the request
func (c *Call[T]) Go() (T, error) {
	var out T
	if c.err != nil {
		return out, c.err
	}
	err := c.b.tr.call(c.ctx, c.method, c.params, c.business, &out)
	return out, err
}

// API opens an escape hatch for any method that has no dedicated chain yet
func (b *Bot) API(method string) *Call[json.RawMessage] {
	return newCall[json.RawMessage](b, method)
}

// Me calls getMe
func (b *Bot) Me() *Call[*User] { return newCall[*User](b, "getMe") }

// failCall returns a Call that reports err from Go()
func failCall[T any](b *Bot, err error) *Call[T] {
	c := newCall[T](b, "")
	c.err = err
	return c
}
