package gobale

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
)

// Handler processes an update; middlewares call c.Next() to continue the chain
type Handler func(*Ctx)

// Ctx carries one update through the middleware chain
type Ctx struct {
	Bot      *Bot
	Update   *Update
	Message  *Message
	Callback *CallbackQuery

	ctx      context.Context
	handlers []Handler
	idx      int

	mu   sync.RWMutex
	keys map[string]any

	cmd       string
	cand      *candidate
	prefix    string
	unknown   bool
	flags     map[string]any
	flagSet   map[string]bool
	args      []string
	payload   string
	params    map[string]string
	paramList []string

	session  *Session
	answered bool
	lang     string
	log      *slog.Logger
}

func (b *Bot) newCtx(u *Update) *Ctx {
	c := &Ctx{Bot: b, Update: u, ctx: b.workCtx, idx: -1}
	switch {
	case u.CallbackQuery != nil:
		c.Callback = u.CallbackQuery
		c.Message = u.CallbackQuery.Message
	case u.EditedMessage != nil:
		c.Message = u.EditedMessage
	default:
		c.Message = u.Message
	}
	c.parseCandidate()
	return c
}

// Next runs the remaining handlers of the chain
func (c *Ctx) Next() {
	c.idx++
	for c.idx < len(c.handlers) {
		c.handlers[c.idx](c)
		c.idx++
	}
}

// Abort stops the chain after the current handler returns
func (c *Ctx) Abort() { c.idx = len(c.handlers) }

// Context returns the request context
func (c *Ctx) Context() context.Context { return c.ctx }

// Set stores request-scoped data for later handlers
func (c *Ctx) Set(key string, val any) {
	c.mu.Lock()
	if c.keys == nil {
		c.keys = map[string]any{}
	}
	c.keys[key] = val
	c.mu.Unlock()
}

// Get reads request-scoped data
func (c *Ctx) Get(key string) (any, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	v, ok := c.keys[key]
	return v, ok
}

// CtxGet reads typed request-scoped data stored with Ctx.Set
func CtxGet[T any](c *Ctx, key string) (T, bool) {
	v, ok := c.Get(key)
	if !ok {
		var zero T
		return zero, false
	}
	t, ok := v.(T)
	return t, ok
}

// Go runs fn in a safe goroutine bound to the bot lifetime
func (c *Ctx) Go(fn func()) { c.Bot.Go(fn) }

// ChatID returns the chat of the update, 0 when unknown
func (c *Ctx) ChatID() int64 {
	if c.Message != nil {
		return c.Message.Chat.ID
	}
	return 0
}

// From returns the acting user
func (c *Ctx) From() *User {
	switch {
	case c.Callback != nil:
		return &c.Callback.From
	case c.Update.PreCheckoutQuery != nil:
		return &c.Update.PreCheckoutQuery.From
	case c.Message != nil:
		return c.Message.From
	}
	return nil
}

// UserID returns the acting user id, 0 when unknown
func (c *Ctx) UserID() int64 {
	if u := c.From(); u != nil {
		return u.ID
	}
	return 0
}

// Text returns message text or caption
func (c *Ctx) Text() string {
	if c.Message == nil || c.Callback != nil {
		return ""
	}
	if c.Bot.normDigits {
		return ToEnDigits(c.Message.Content())
	}
	return c.Message.Content()
}

// matchTexts lists the texts a message is matched against: the preferred form first, then the other one
func (c *Ctx) matchTexts() []string {
	raw := strings.TrimSpace(c.Message.Content())
	if raw == "" {
		return nil
	}
	norm := ToEnDigits(raw)
	switch {
	case norm == raw:
		return []string{raw}
	case c.Bot.normDigits:
		return []string{norm, raw}
	}
	return []string{raw, norm}
}

// Cmd returns the lowercase command name without slash
func (c *Ctx) Cmd() string { return c.cmd }

// Args returns whitespace separated command arguments
func (c *Ctx) Args() []string { return c.args }

// Arg returns the i-th argument or the fallback
func (c *Ctx) Arg(i int, fallback ...string) string {
	if i >= 0 && i < len(c.args) {
		return c.args[i]
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return ""
}

// ArgInt parses the i-th argument, accepting Persian and Arabic digits
func (c *Ctx) ArgInt(i int, fallback ...int) int {
	if n, err := strconv.Atoi(ToEnDigits(c.Arg(i))); err == nil {
		return n
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return 0
}

// ArgsFrom joins arguments starting at index i
func (c *Ctx) ArgsFrom(i int) string {
	if i < 0 || i >= len(c.args) {
		return ""
	}
	return strings.Join(c.args[i:], " ")
}

// Payload returns everything after the command
func (c *Ctx) Payload() string { return c.payload }

// StartParam returns the deep link parameter of /start
func (c *Ctx) StartParam() string {
	if c.cmd == "start" {
		return c.payload
	}
	return ""
}

// CallbackData returns the raw callback data
func (c *Ctx) CallbackData() string {
	if c.Callback != nil {
		return c.Callback.Data
	}
	return ""
}

// Param returns a named callback parameter or regex group
func (c *Ctx) Param(name string) string { return c.params[name] }

// ParamAt returns a positional route parameter
func (c *Ctx) ParamAt(i int) string {
	if i >= 0 && i < len(c.paramList) {
		return c.paramList[i]
	}
	return ""
}

// ParamInt64 parses a named parameter
func (c *Ctx) ParamInt64(name string, fallback ...int64) int64 {
	if n, err := strconv.ParseInt(ToEnDigits(c.Param(name)), 10, 64); err == nil {
		return n
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return 0
}

// ParamInt parses a named parameter as int
func (c *Ctx) ParamInt(name string, fallback ...int) int {
	if len(fallback) > 0 {
		return int(c.ParamInt64(name, int64(fallback[0])))
	}
	return int(c.ParamInt64(name))
}

// IsPrivate reports a private chat
func (c *Ctx) IsPrivate() bool { return c.Message != nil && c.Message.Chat.Type == ChatPrivate }

// IsGroup reports a group chat
func (c *Ctx) IsGroup() bool { return c.Message != nil && c.Message.Chat.Type == ChatGroup }

// IsChannel reports a channel
func (c *Ctx) IsChannel() bool { return c.Message != nil && c.Message.Chat.Type == ChatChannel }

// IsEdited reports an edited_message update
func (c *Ctx) IsEdited() bool { return c.Update.EditedMessage != nil }

// IsOwner reports whether the acting user is a registered bot owner
func (c *Ctx) IsOwner() bool { return c.Bot.IsOwner(c.UserID()) }

// IsAdmin reports whether the acting user administers the current chat (private chats count as admin)
func (c *Ctx) IsAdmin() bool {
	if c.IsPrivate() {
		return true
	}
	ok, _ := c.Bot.IsAdmin(c.ctx, c.ChatID(), c.UserID())
	return ok
}

// Session returns the persistent session of this user in this chat
func (c *Ctx) Session() *Session {
	if c.session == nil {
		chat, user := c.ChatID(), c.UserID()
		if chat == 0 {
			chat = user
		}
		c.session = &Session{c: c, key: SessionKey{Chat: chat, User: user}}
	}
	return c.session
}

// State returns the FSM state
func (c *Ctx) State() string { return c.Session().State() }

// SetState moves the FSM to a new state
func (c *Ctx) SetState(state string) { c.Session().SetState(state) }

// ClearState leaves the FSM state and keeps session data
func (c *Ctx) ClearState() { c.Session().SetState("") }

// Typing shows the typing indicator
func (c *Ctx) Typing() { c.Action(ActionTyping) }

// Chat opens the chat administration chain for the current chat
func (c *Ctx) Chat() *ChatChain { return c.Bot.Chat(c.ChatID()).withCtx(c.ctx) }

// ForwardTo opens a send chain that forwards the current message to targetChat
func (c *Ctx) ForwardTo(targetChat any) *SendChain {
	s := c.Bot.Send(targetChat).Context(c.ctx)
	if c.Message == nil {
		s.err = ErrEmptyMessage
		return s
	}
	return s.Forward(c.ChatID(), c.Message.MessageID)
}

// CopyTo opens a send chain that copies the current message without a forward header to targetChat
func (c *Ctx) CopyTo(targetChat any) *SendChain {
	s := c.Bot.Send(targetChat).Context(c.ctx)
	if c.Message == nil {
		s.err = ErrEmptyMessage
		return s
	}
	return s.Copy(c.ChatID(), c.Message.MessageID)
}

// Target resolves the user a moderation command points at: reply target, first numeric argument or mention
func (c *Ctx) Target() (int64, bool) {
	if c.Message != nil && c.Message.ReplyToMessage != nil && c.Message.ReplyToMessage.From != nil {
		return c.Message.ReplyToMessage.From.ID, true
	}
	for _, a := range c.args {
		if n, err := strconv.ParseInt(ToEnDigits(a), 10, 64); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

func (c *Ctx) String() string {
	return fmt.Sprintf("Ctx{update:%d chat:%d user:%d}", c.Update.UpdateID, c.ChatID(), c.UserID())
}
