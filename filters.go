package gobale

import (
	"regexp"
	"slices"
	"strings"
)

// Filter is a reusable condition on an update; combine with And, Or and Not
//
//	bot.On().Photo().When(gobale.Group().And(gobale.Admin().Not())).Do(deletePhoto)
type Filter func(*Ctx) bool

// And is true when both filters are true
func (f Filter) And(g Filter) Filter { return func(c *Ctx) bool { return f(c) && g(c) } }

// Or is true when either filter is true
func (f Filter) Or(g Filter) Filter { return func(c *Ctx) bool { return f(c) || g(c) } }

// Not negates the filter
func (f Filter) Not() Filter { return func(c *Ctx) bool { return !f(c) } }

// All is true when every filter is true (true for none)
func All(fs ...Filter) Filter {
	return func(c *Ctx) bool {
		for _, f := range fs {
			if !f(c) {
				return false
			}
		}
		return true
	}
}

// Any is true when at least one filter is true (false for none)
func Any(fs ...Filter) Filter {
	return func(c *Ctx) bool {
		for _, f := range fs {
			if f(c) {
				return true
			}
		}
		return false
	}
}

// Private matches private chats
func Private() Filter { return func(c *Ctx) bool { return c.IsPrivate() } }

// Group matches group chats
func Group() Filter { return func(c *Ctx) bool { return c.IsGroup() } }

// Channel matches channels
func Channel() Filter { return func(c *Ctx) bool { return c.IsChannel() } }

// Admin matches chat administrators (private chats count as admin)
func Admin() Filter { return func(c *Ctx) bool { return c.IsAdmin() } }

// Owner matches bot owners
func Owner() Filter { return func(c *Ctx) bool { return c.IsOwner() } }

// Callback matches button presses
func Callback() Filter { return func(c *Ctx) bool { return c.Callback != nil } }

// Edited matches edited messages
func Edited() Filter { return func(c *Ctx) bool { return c.IsEdited() } }

// IsReply matches messages that reply to another message
func IsReply() Filter {
	return func(c *Ctx) bool { return c.Message != nil && c.Callback == nil && c.Message.ReplyToMessage != nil }
}

// Forwarded matches forwarded messages
func Forwarded() Filter {
	return func(c *Ctx) bool {
		m := c.Message
		return m != nil && c.Callback == nil && (m.ForwardFrom != nil || m.ForwardFromChat != nil || m.ForwardDate != 0)
	}
}

// HasText matches messages with text or a caption
func HasText() Filter { return func(c *Ctx) bool { return strings.TrimSpace(c.Text()) != "" } }

// OfKind matches messages of the given content kinds
func OfKind(kinds ...Kind) Filter {
	return func(c *Ctx) bool {
		return c.Message != nil && c.Callback == nil && slices.Contains(kinds, c.Message.Kind())
	}
}

// From matches the given user ids
func From(ids ...int64) Filter { return func(c *Ctx) bool { return slices.Contains(ids, c.UserID()) } }

// InChat matches the given chat ids
func InChat(ids ...int64) Filter {
	return func(c *Ctx) bool { return slices.Contains(ids, c.ChatID()) }
}

// Lang matches Bale language codes such as "fa" (prefix match, so "fa" also matches "fa-IR")
func Lang(codes ...string) Filter {
	return func(c *Ctx) bool {
		u := c.From()
		if u == nil {
			return false
		}
		l := strings.ToLower(u.LanguageCode)
		return slices.ContainsFunc(codes, func(code string) bool { return l == code || strings.HasPrefix(l, code+"-") })
	}
}

// Contains matches texts that contain sub
func Contains(sub string) Filter { return func(c *Ctx) bool { return strings.Contains(c.Text(), sub) } }

// Matches matches texts against a regular expression
func Matches(expr string) Filter {
	re := regexp.MustCompile(expr)
	return func(c *Ctx) bool { return re.MatchString(c.Text()) }
}

// Func turns any function into a Filter, mostly for readability
func Func(fn func(*Ctx) bool) Filter { return fn }

// When runs the route only when the filter is true; several When calls must all pass
func (r *Route) When(f Filter) *Route { return r.Guard(f) }

// Unless runs the route only when the filter is false
func (r *Route) Unless(f Filter) *Route { return r.Guard(f.Not()) }

// If applies a middleware only when the filter is true, otherwise the chain just continues
//
//	bot.On().Use(gobale.If(gobale.Group(), antiSpam))
func If(f Filter, mw Handler) Handler {
	return func(c *Ctx) {
		if f(c) {
			mw(c)
			return
		}
		c.Next()
	}
}
