// Package conv runs imperative multi-step conversations inside a handler without blocking the chat dispatcher:
//
//	cm := conv.New().Mount(bot)
//	bot.On().Cmd("order").Do(func(c *gobale.Ctx) {
//		cm.Start(c, func(s *conv.Session) {
//			s.Say("نام خود را بفرستید:")
//			name, err := s.AskText(2 * time.Minute)
//			if err != nil {
//				return
//			}
//			s.Say("سلام " + name)
//		})
//	})
package conv

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale"
)

// Conversation errors
var (
	ErrTimeout   = errors.New("conv: user did not respond in time")
	ErrCancelled = errors.New("conv: conversation was cancelled")
)

type convKey struct{ chat, user int64 }

type stepReq struct {
	c   *gobale.Ctx
	ack chan struct{}
}

// Manager tracks active conversations and routes replies to them
type Manager struct {
	bot       *gobale.Bot
	cancels   []string
	cancelMsg string
	onCancel  func(*gobale.Ctx)

	mu     sync.Mutex
	active map[convKey]*Session
}

// New creates a conversation manager with default cancel words ("/cancel", "لغو")
func New() *Manager {
	return &Manager{
		cancels:   []string{"/cancel", "لغو"},
		cancelMsg: "عملیات لغو شد.",
		active:    map[convKey]*Session{},
	}
}

// CancelWords replaces the texts that cancel an active conversation
func (m *Manager) CancelWords(words ...string) *Manager {
	m.cancels = words
	return m
}

// CancelMessage sets the default message sent when a user cancels
func (m *Manager) CancelMessage(msg string) *Manager {
	m.cancelMsg = msg
	return m
}

// OnCancel sets a custom handler called when the user cancels
func (m *Manager) OnCancel(fn func(*gobale.Ctx)) *Manager {
	m.onCancel = fn
	return m
}

// Mount installs the conversation middleware and cancels active conversations on shutdown
func (m *Manager) Mount(bot *gobale.Bot) *Manager {
	m.bot = bot
	bot.On().Use(m.Middleware())
	bot.On().Stop().Do(func(*gobale.Bot) { m.Stop() })
	return m
}

// Active returns the number of currently running conversations
func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

// Cancel terminates an active conversation for (chat, user)
func (m *Manager) Cancel(chat, user int64) {
	k := convKey{chat: chat, user: user}
	m.mu.Lock()
	s := m.active[k]
	if s != nil {
		delete(m.active, k)
	}
	m.mu.Unlock()
	if s != nil {
		s.cancel()
	}
}

// Stop cancels all active conversations
func (m *Manager) Stop() {
	m.mu.Lock()
	all := make([]*Session, 0, len(m.active))
	for k, s := range m.active {
		all = append(all, s)
		delete(m.active, k)
	}
	m.mu.Unlock()
	for _, s := range all {
		s.cancel()
	}
}

func (m *Manager) isCancel(text string) bool {
	text = strings.TrimSpace(text)
	for _, w := range m.cancels {
		if strings.EqualFold(text, w) {
			return true
		}
	}
	return false
}

// Middleware intercepts updates belonging to an active conversation
func (m *Manager) Middleware() gobale.Handler {
	return func(c *gobale.Ctx) {
		k := convKey{chat: c.ChatID(), user: c.UserID()}
		m.mu.Lock()
		s := m.active[k]
		m.mu.Unlock()
		if s == nil {
			c.Next()
			return
		}
		if c.Callback == nil && m.isCancel(c.Text()) {
			m.mu.Lock()
			if m.active[k] == s {
				delete(m.active, k)
			}
			m.mu.Unlock()
			s.cancel()
			c.Abort()
			if m.onCancel != nil {
				m.onCancel(c)
			} else if m.cancelMsg != "" {
				_, _ = c.Reply().Text(m.cancelMsg).Go()
			}
			return
		}
		ack := make(chan struct{})
		select {
		case s.inCh <- stepReq{c: c, ack: ack}:
			<-ack
			c.Abort()
		case <-s.ctx.Done():
			c.Next()
		}
	}
}

// Start begins a conversation for the current chat and user, replacing any existing one for the same pair.
// It returns once fn reaches its first Ask/Wait call or finishes.
func (m *Manager) Start(c *gobale.Ctx, fn func(*Session)) {
	bot := m.bot
	if bot == nil {
		bot = c.Bot
	}
	k := convKey{chat: c.ChatID(), user: c.UserID()}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	s := &Session{
		m:       m,
		bot:     bot,
		key:     k,
		ctx:     ctx,
		cancel:  cancel,
		inCh:    make(chan stepReq),
		stepAck: ready,
	}
	m.mu.Lock()
	old := m.active[k]
	m.active[k] = s
	m.mu.Unlock()
	if old != nil {
		old.cancel()
	}
	bot.Go(func() {
		defer s.finish()
		fn(s)
	})
	<-ready
}

// Session drives one user's imperative conversation
type Session struct {
	m      *Manager
	bot    *gobale.Bot
	key    convKey
	ctx    context.Context
	cancel context.CancelFunc
	inCh   chan stepReq

	mu      sync.Mutex
	stepAck chan struct{}
}

func (s *Session) ackStep() {
	s.mu.Lock()
	ch := s.stepAck
	s.stepAck = nil
	s.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (s *Session) finish() {
	s.m.mu.Lock()
	if s.m.active[s.key] == s {
		delete(s.m.active, s.key)
	}
	s.m.mu.Unlock()
	s.cancel()
	s.ackStep()
}

// Context returns a context cancelled when the conversation ends or is cancelled
func (s *Session) Context() context.Context { return s.ctx }

// Bot returns the underlying Bot
func (s *Session) Bot() *gobale.Bot { return s.bot }

// ChatID returns the conversation chat id
func (s *Session) ChatID() int64 { return s.key.chat }

// UserID returns the conversation user id
func (s *Session) UserID() int64 { return s.key.user }

// Say sends a message to the conversation chat; items accept label,data pairs, Btn() builders or gobale.Row
func (s *Session) Say(text string, items ...any) (*gobale.Message, error) {
	sc := s.bot.Send(s.key.chat).Context(s.ctx).Text(text)
	var loose []any
	flush := func() {
		if len(loose) > 0 {
			sc.Buttons(loose...)
			loose = nil
		}
	}
	for _, it := range items {
		if r, ok := it.(gobale.Row); ok {
			flush()
			sc.Buttons(r...)
			continue
		}
		loose = append(loose, it)
	}
	flush()
	return sc.Go()
}

// Ask waits until the user sends an update satisfying pred (nil accepts any update).
// When an update fails pred and retryMsg is non-empty, retryMsg is sent and waiting continues.
func (s *Session) Ask(timeout time.Duration, pred func(*gobale.Ctx) bool, retryMsg ...string) (*gobale.Ctx, error) {
	var timer *time.Timer
	var tch <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		tch = timer.C
	}
	for {
		s.ackStep()
		select {
		case req := <-s.inCh:
			if pred != nil && !pred(req.c) {
				if len(retryMsg) > 0 && retryMsg[0] != "" {
					if req.c.Callback != nil {
						_ = req.c.Alert(retryMsg[0])
					} else {
						_, _ = req.c.Reply().Text(retryMsg[0]).Go()
					}
				}
				s.mu.Lock()
				s.stepAck = req.ack
				s.mu.Unlock()
				continue
			}
			s.mu.Lock()
			s.stepAck = req.ack
			s.mu.Unlock()
			return req.c, nil
		case <-tch:
			return nil, ErrTimeout
		case <-s.ctx.Done():
			return nil, ErrCancelled
		}
	}
}

func retryOr(custom []string, def string) string {
	if len(custom) > 0 {
		return custom[0]
	}
	return def
}

// AskText waits for a non-empty text message
func (s *Session) AskText(timeout time.Duration, retryMsg ...string) (string, error) {
	c, err := s.Ask(timeout, func(c *gobale.Ctx) bool {
		return c.Callback == nil && strings.TrimSpace(c.Text()) != ""
	}, retryOr(retryMsg, "لطفاً یک پیام متنی بفرستید."))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(c.Text()), nil
}

// AskInt waits for an integer (Persian and Arabic digits accepted)
func (s *Session) AskInt(timeout time.Duration, retryMsg ...string) (int64, error) {
	var out int64
	_, err := s.Ask(timeout, func(c *gobale.Ctx) bool {
		if c.Callback != nil {
			return false
		}
		n, perr := strconv.ParseInt(gobale.ToEnDigits(strings.TrimSpace(c.Text())), 10, 64)
		if perr != nil {
			return false
		}
		out = n
		return true
	}, retryOr(retryMsg, "لطفاً یک عدد صحیح وارد کنید."))
	return out, err
}

// AskPhoto waits for a photo message
func (s *Session) AskPhoto(timeout time.Duration, retryMsg ...string) (*gobale.Ctx, error) {
	return s.Ask(timeout, func(c *gobale.Ctx) bool {
		return c.Callback == nil && c.Message != nil && len(c.Message.Photo) > 0
	}, retryOr(retryMsg, "لطفاً یک تصویر ارسال کنید."))
}

// AskDocument waits for a document message
func (s *Session) AskDocument(timeout time.Duration, retryMsg ...string) (*gobale.Ctx, error) {
	return s.Ask(timeout, func(c *gobale.Ctx) bool {
		return c.Callback == nil && c.Message != nil && c.Message.Document != nil
	}, retryOr(retryMsg, "لطفاً یک فایل ارسال کنید."))
}

// AskLocation waits for a shared location
func (s *Session) AskLocation(timeout time.Duration, retryMsg ...string) (*gobale.Ctx, error) {
	return s.Ask(timeout, func(c *gobale.Ctx) bool {
		return c.Callback == nil && c.Message != nil && c.Message.Location != nil
	}, retryOr(retryMsg, "لطفاً موقعیت مکانی خود را ارسال کنید."))
}

// AskContact waits for a shared contact (use c.VerifiedPhone() to check ownership)
func (s *Session) AskContact(timeout time.Duration, retryMsg ...string) (*gobale.Ctx, error) {
	return s.Ask(timeout, func(c *gobale.Ctx) bool {
		return c.Callback == nil && c.Message != nil && c.Message.Contact != nil
	}, retryOr(retryMsg, "لطفاً مخاطب خود را به اشتراک بگذارید."))
}

// AskCallback waits for an inline button press whose callback_data starts with prefix ("" matches any)
func (s *Session) AskCallback(prefix string, timeout time.Duration, retryMsg ...string) (*gobale.Ctx, error) {
	return s.Ask(timeout, func(c *gobale.Ctx) bool {
		return c.Callback != nil && (prefix == "" || strings.HasPrefix(c.CallbackData(), prefix))
	}, retryOr(retryMsg, "لطفاً یکی از دکمه‌ها را انتخاب کنید."))
}
