// Package support implements a multi-operator ticketing system with claim, transfer, close and reply-to-answer routing
package support

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strconv"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale"
)

// Status of a support ticket
type Status string

// Ticket statuses
const (
	StatusOpen    Status = "open"    // waiting for an operator
	StatusWaiting Status = "waiting" // operator replied, waiting for customer
	StatusClosed  Status = "closed"
)

const maxNoticeMsgs = 32

// Support errors
var (
	ErrNoLister       = errors.New("support: the Store does not implement gobale.Lister")
	ErrTicketClosed   = errors.New("support: ticket is closed")
	ErrAlreadyClaimed = errors.New("support: ticket is already assigned to another agent")
	ErrLockTimeout    = errors.New("support: could not acquire lock")
)

// AgentMsg identifies a ticket notification message sent to an operator or support group
type AgentMsg struct {
	Chat  int64
	MsgID int64
}

// Ticket is one customer support thread
type Ticket struct {
	ID         int64
	User       int64
	Chat       int64
	AssignedTo int64 // 0 when unassigned
	Status     Status
	Created    time.Time
	Updated    time.Time
	NoticeMsgs []AgentMsg
}

// Config configures the support system
type Config struct {
	// Agents lists operator user/chat ids that receive unassigned tickets
	Agents []int64
	// SupportGroup optionally routes tickets into a single group chat instead of/alongside agent DMs
	SupportGroup int64
	// AllowOwners also allows registered bot owners to claim, transfer, reply and close tickets
	AllowOwners bool
	// AutoOpen registers an On().Msg() route that automatically opens/routes private messages from customers
	AutoOpen bool

	OnOpen  func(t *Ticket, c *gobale.Ctx)
	OnReply func(t *Ticket, byAgent bool, c *gobale.Ctx)
	OnClose func(t *Ticket, closedBy int64, c *gobale.Ctx)
}

// Support manages customer tickets and operator routing
type Support struct {
	bot      *gobale.Bot
	store    gobale.Store
	cfg      Config
	ticketNS int64
	activeNS int64
	msgNS    int64
	seqNS    int64

	agentMu  sync.RWMutex
	agents   []int64
	agentSet map[int64]bool

	seqMu       sync.Mutex
	ticketLocks [64]sync.Mutex
	userLocks   [64]sync.Mutex
}

// New creates a support manager on the bot Store
func New(bot *gobale.Bot, cfg Config) *Support {
	s := &Support{
		bot:      bot,
		store:    bot.Store(),
		cfg:      cfg,
		ticketNS: gobale.Namespace(7),
		activeNS: gobale.Namespace(9),
		msgNS:    gobale.Namespace(10),
		seqNS:    gobale.Namespace(11),
		agentSet: map[int64]bool{},
	}
	for _, id := range cfg.Agents {
		if id != 0 && !s.agentSet[id] {
			s.agentSet[id] = true
			s.agents = append(s.agents, id)
		}
	}
	return s
}

// AddAgent registers an operator at runtime
func (s *Support) AddAgent(id int64) {
	if id == 0 {
		return
	}
	s.agentMu.Lock()
	if !s.agentSet[id] {
		s.agentSet[id] = true
		s.agents = append(s.agents, id)
	}
	s.agentMu.Unlock()
}

// RemoveAgent removes an operator at runtime
func (s *Support) RemoveAgent(id int64) {
	s.agentMu.Lock()
	if s.agentSet[id] {
		delete(s.agentSet, id)
		filtered := s.agents[:0]
		for _, a := range s.agents {
			if a != id {
				filtered = append(filtered, a)
			}
		}
		s.agents = filtered
	}
	s.agentMu.Unlock()
}

// Agents returns the current operator ids
func (s *Support) Agents() []int64 {
	s.agentMu.RLock()
	defer s.agentMu.RUnlock()
	return append([]int64(nil), s.agents...)
}

// IsAgent reports whether userID is an operator (or bot owner when AllowOwners is enabled)
func (s *Support) IsAgent(userID int64) bool {
	if userID <= 0 {
		return false
	}
	s.agentMu.RLock()
	ok := s.agentSet[userID]
	s.agentMu.RUnlock()
	return ok || (s.cfg.AllowOwners && s.bot.IsOwner(userID))
}

func (s *Support) acquire(ctx context.Context, local *sync.Mutex, key string) (func(), bool) {
	local.Lock()
	lk, isDist := s.store.(gobale.Locker)
	if !isDist {
		return local.Unlock, true
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		distUnlock, ok, err := lk.Acquire(ctx, key, 15*time.Second)
		if err == nil && ok {
			return func() {
				distUnlock()
				local.Unlock()
			}, true
		}
		if err != nil || time.Now().After(deadline) || ctx.Err() != nil {
			local.Unlock()
			return nil, false
		}
		t := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			local.Unlock()
			return nil, false
		case <-t.C:
		}
	}
}

func (s *Support) lockTicket(ctx context.Context, id int64) (func(), bool) {
	return s.acquire(ctx, &s.ticketLocks[uint64(id)%uint64(len(s.ticketLocks))], "support:ticket:"+strconv.FormatInt(id, 10))
}

func (s *Support) lockUser(ctx context.Context, id int64) (func(), bool) {
	return s.acquire(ctx, &s.userLocks[uint64(id)%uint64(len(s.userLocks))], "support:user:"+strconv.FormatInt(id, 10))
}

func (s *Support) lockSeq(ctx context.Context) (func(), bool) {
	return s.acquire(ctx, &s.seqMu, "support:seq")
}

func num(d map[string]any, k string) int64 {
	switch n := d[k].(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

func decodeAgentMsgs(raw any) []AgentMsg {
	var out []AgentMsg
	switch list := raw.(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				chat, msgID := num(m, "chat"), num(m, "msg")
				if chat != 0 && msgID != 0 {
					out = append(out, AgentMsg{Chat: chat, MsgID: msgID})
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			chat, msgID := num(m, "chat"), num(m, "msg")
			if chat != 0 && msgID != 0 {
				out = append(out, AgentMsg{Chat: chat, MsgID: msgID})
			}
		}
	}
	return out
}

func encodeAgentMsgs(msgs []AgentMsg) []map[string]any {
	if len(msgs) == 0 {
		return nil
	}
	if len(msgs) > maxNoticeMsgs {
		msgs = msgs[len(msgs)-maxNoticeMsgs:]
	}
	out := make([]map[string]any, len(msgs))
	for i, m := range msgs {
		out[i] = map[string]any{"chat": m.Chat, "msg": m.MsgID}
	}
	return out
}

func (s *Support) nextTicketID(ctx context.Context) (int64, error) {
	unlock, ok := s.lockSeq(ctx)
	if !ok {
		return 0, ErrLockTimeout
	}
	defer unlock()
	var next int64 = 1
	key := gobale.SessionKey{Chat: s.seqNS, User: 1}
	if d, err := s.store.Load(ctx, key); err != nil {
		return 0, err
	} else if d != nil {
		if n := num(d.Data, "seq"); n >= 1 {
			next = n + 1
		}
	}
	if err := s.store.Save(ctx, key, &gobale.SessionData{Data: map[string]any{"seq": next}}); err != nil {
		return 0, err
	}
	return next, nil
}

func (s *Support) saveTicket(ctx context.Context, t *Ticket) error {
	t.Updated = time.Now()
	data := map[string]any{
		"user":     t.User,
		"chat":     t.Chat,
		"assigned": t.AssignedTo,
		"created":  t.Created.UnixMilli(),
		"updated":  t.Updated.UnixMilli(),
	}
	if enc := encodeAgentMsgs(t.NoticeMsgs); len(enc) > 0 {
		data["agent_msgs"] = enc
	}
	return s.store.Save(ctx, gobale.SessionKey{Chat: s.ticketNS, User: t.ID}, &gobale.SessionData{
		State: string(t.Status),
		Data:  data,
	})
}

// Get loads a ticket by id, returning nil when not found
func (s *Support) Get(ctx context.Context, id int64) (*Ticket, error) {
	d, err := s.store.Load(ctx, gobale.SessionKey{Chat: s.ticketNS, User: id})
	if err != nil || d == nil {
		return nil, err
	}
	return &Ticket{
		ID:         id,
		User:       num(d.Data, "user"),
		Chat:       num(d.Data, "chat"),
		AssignedTo: num(d.Data, "assigned"),
		Status:     Status(d.State),
		Created:    time.UnixMilli(num(d.Data, "created")),
		Updated:    time.UnixMilli(num(d.Data, "updated")),
		NoticeMsgs: decodeAgentMsgs(d.Data["agent_msgs"]),
	}, nil
}

// ActiveOf returns the user's open or waiting ticket id (0 if none)
func (s *Support) ActiveOf(ctx context.Context, userID int64) (int64, error) {
	d, err := s.store.Load(ctx, gobale.SessionKey{Chat: s.activeNS, User: userID})
	if err != nil || d == nil {
		return 0, err
	}
	return num(d.Data, "ticket"), nil
}

func (s *Support) setActive(ctx context.Context, userID, ticketID int64) error {
	if ticketID == 0 {
		return s.store.Delete(ctx, gobale.SessionKey{Chat: s.activeNS, User: userID})
	}
	return s.store.Save(ctx, gobale.SessionKey{Chat: s.activeNS, User: userID}, &gobale.SessionData{
		Data: map[string]any{"ticket": ticketID},
	})
}

func msgHash(chatID, msgID int64) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:%d", chatID, msgID)
	return int64(h.Sum64()>>1) + 1
}

func (s *Support) linkMsg(ctx context.Context, chatID, msgID, ticketID int64) {
	if msgID == 0 || ticketID == 0 {
		return
	}
	_ = s.store.Save(ctx, gobale.SessionKey{Chat: s.msgNS, User: msgHash(chatID, msgID)}, &gobale.SessionData{
		Data: map[string]any{"ticket": ticketID},
	})
}

func (s *Support) ticketByMsg(ctx context.Context, chatID, msgID int64) int64 {
	if msgID == 0 {
		return 0
	}
	d, err := s.store.Load(ctx, gobale.SessionKey{Chat: s.msgNS, User: msgHash(chatID, msgID)})
	if err != nil || d == nil {
		return 0
	}
	return num(d.Data, "ticket")
}

func (s *Support) editNotices(ctx context.Context, notices []AgentMsg, skipChat, skipMsgID int64, text string) {
	for _, m := range notices {
		if m.Chat == skipChat && m.MsgID == skipMsgID {
			continue
		}
		_, _ = s.bot.Edit(m.Chat, m.MsgID).Context(ctx).Text(text).ClearButtons().Go()
	}
}

// List returns tickets optionally filtered by status (requires gobale.Lister on Store)
func (s *Support) List(ctx context.Context, statuses ...Status) ([]*Ticket, error) {
	l, ok := s.store.(gobale.Lister)
	if !ok {
		return nil, ErrNoLister
	}
	ids, err := l.List(ctx, s.ticketNS)
	if err != nil {
		return nil, err
	}
	want := map[Status]bool{}
	for _, st := range statuses {
		want[st] = true
	}
	var out []*Ticket
	for _, id := range ids {
		t, err := s.Get(ctx, id)
		if err != nil || t == nil {
			continue
		}
		if len(want) > 0 && !want[t.Status] {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func (s *Support) targets(assignedTo int64) []int64 {
	if assignedTo != 0 {
		return []int64{assignedTo}
	}
	if s.cfg.SupportGroup != 0 {
		return []int64{s.cfg.SupportGroup}
	}
	return s.Agents()
}

func (s *Support) ticketButtons(t *Ticket) []any {
	var row gobale.Row
	if t.AssignedTo == 0 {
		row = append(row, gobale.Btn("🙋‍♂️ پذیرش تیکت").Data(gobale.CB("sp.claim", t.ID)).Primary())
	} else if len(s.Agents()) > 1 {
		row = append(row, gobale.Btn("🔄 ارجاع").Data(gobale.CB("sp.xfer", t.ID)))
	}
	row = append(row, gobale.Btn("✅ بستن تیکت").Data(gobale.CB("sp.close", t.ID)).Danger())
	return []any{row}
}

func (s *Support) header(t *Ticket, from *gobale.User) string {
	who := strconv.FormatInt(t.User, 10)
	if from != nil {
		who = from.FullName() + " (" + strconv.FormatInt(t.User, 10) + ")"
	}
	status := "باز"
	if t.AssignedTo != 0 {
		status = fmt.Sprintf("در دست اپراتور %d", t.AssignedTo)
	}
	return fmt.Sprintf("📩 تیکت #%d | %s\nوضعیت: %s", t.ID, who, status)
}

// Handle routes both agent replies (when replying to a ticket message) and customer messages
func (s *Support) Handle(c *gobale.Ctx) {
	if c.Message == nil {
		return
	}
	if s.tryAgentReply(c) {
		return
	}
	if c.IsPrivate() {
		s.HandleCustomer(c)
	}
}

// Open explicitly creates a new ticket for the current user (closing any previous active one)
func (s *Support) Open(c *gobale.Ctx) (*Ticket, error) {
	unlock, ok := s.lockUser(c.Context(), c.UserID())
	if !ok {
		return nil, ErrLockTimeout
	}
	defer unlock()
	id, err := s.nextTicketID(c.Context())
	if err != nil {
		return nil, err
	}
	t := &Ticket{
		ID:      id,
		User:    c.UserID(),
		Chat:    c.ChatID(),
		Status:  StatusOpen,
		Created: time.Now(),
	}
	if err := s.saveTicket(c.Context(), t); err != nil {
		return nil, err
	}
	if err := s.setActive(c.Context(), c.UserID(), t.ID); err != nil {
		return nil, err
	}
	if s.cfg.OnOpen != nil {
		s.cfg.OnOpen(t, c)
	}
	return t, nil
}

// HandleCustomer routes a customer message into their active ticket or opens a new ticket
func (s *Support) HandleCustomer(c *gobale.Ctx) {
	if c.Message == nil || c.UserID() == 0 {
		return
	}
	destinations := s.targets(0)
	if len(destinations) == 0 {
		_, _ = c.Say("در حال حاضر اپراتوری برای پاسخگویی ثبت نشده است.")
		return
	}

	unlockUser, ok := s.lockUser(c.Context(), c.UserID())
	if !ok {
		_, _ = c.Say("خطای موقت؛ دوباره تلاش کنید.")
		return
	}
	tid, err := s.ActiveOf(c.Context(), c.UserID())
	if err != nil {
		unlockUser()
		_, _ = c.Say("خطا در ثبت پیام؛ دوباره تلاش کنید.")
		return
	}
	var t *Ticket
	isNew := false
	if tid != 0 {
		t, _ = s.Get(c.Context(), tid)
		if t != nil && t.Status == StatusClosed {
			t = nil
		}
	}
	if t == nil {
		isNew = true
		id, err := s.nextTicketID(c.Context())
		if err != nil {
			unlockUser()
			_, _ = c.Say("خطا در ایجاد تیکت؛ دوباره تلاش کنید.")
			return
		}
		t = &Ticket{ID: id, User: c.UserID(), Chat: c.ChatID(), Status: StatusOpen, Created: time.Now()}
		if err := s.saveTicket(c.Context(), t); err != nil {
			unlockUser()
			_, _ = c.Say("خطا در ایجاد تیکت؛ دوباره تلاش کنید.")
			return
		}
		_ = s.setActive(c.Context(), c.UserID(), t.ID)
	} else {
		unlockT, ok := s.lockTicket(c.Context(), t.ID)
		if !ok {
			unlockUser()
			_, _ = c.Say("خطای موقت؛ دوباره تلاش کنید.")
			return
		}
		t.Status = StatusOpen
		_ = s.saveTicket(c.Context(), t)
		unlockT()
	}
	unlockUser()

	if isNew && s.cfg.OnOpen != nil {
		s.cfg.OnOpen(t, c)
	}

	head := s.header(t, c.From())
	var sentNotices []AgentMsg
	for _, dst := range s.targets(t.AssignedTo) {
		sc := s.bot.Send(dst).Context(c.Context()).Text(head)
		for _, r := range s.ticketButtons(t) {
			if row, ok := r.(gobale.Row); ok {
				sc.Buttons(row...)
			}
		}
		if note, err := sc.Go(); err == nil && note != nil {
			s.linkMsg(c.Context(), dst, note.MessageID, t.ID)
			if t.AssignedTo == 0 {
				sentNotices = append(sentNotices, AgentMsg{Chat: dst, MsgID: note.MessageID})
			}
		}
		if fwd, err := c.CopyTo(dst).Go(); err == nil && fwd != nil {
			s.linkMsg(c.Context(), dst, fwd.MessageID, t.ID)
		}
	}

	if len(sentNotices) > 0 {
		if unlockT, locked := s.lockTicket(c.Context(), t.ID); locked {
			cur, err := s.Get(c.Context(), t.ID)
			if err == nil && cur != nil {
				switch {
				case cur.Status == StatusClosed:
					unlockT()
					s.editNotices(c.Context(), sentNotices, 0, 0, fmt.Sprintf("✅ تیکت #%d بسته شد.", cur.ID))
				case cur.AssignedTo != 0:
					assigned := cur.AssignedTo
					unlockT()
					s.editNotices(c.Context(), sentNotices, assigned, 0, fmt.Sprintf("📩 تیکت #%d (کاربر %d)\n✅ توسط اپراتور %d پذیرفته شد.", cur.ID, cur.User, assigned))
				default:
					cur.NoticeMsgs = append(cur.NoticeMsgs, sentNotices...)
					if len(cur.NoticeMsgs) > maxNoticeMsgs {
						cur.NoticeMsgs = cur.NoticeMsgs[len(cur.NoticeMsgs)-maxNoticeMsgs:]
					}
					_ = s.saveTicket(c.Context(), cur)
					unlockT()
				}
			} else {
				unlockT()
			}
		}
	}

	if isNew {
		_, _ = c.Say(fmt.Sprintf("✅ پیام شما با شماره تیکت #%d ثبت شد.", t.ID))
	} else {
		_, _ = c.Say("✅ پیام به تیکت فعلی اضافه شد.")
	}
	if s.cfg.OnReply != nil {
		s.cfg.OnReply(t, false, c)
	}
}

func (s *Support) tryAgentReply(c *gobale.Ctx) bool {
	if c.Message == nil || c.Message.ReplyToMessage == nil {
		return false
	}
	if c.ChatID() != s.cfg.SupportGroup && !s.IsAgent(c.UserID()) {
		return false
	}
	tid := s.ticketByMsg(c.Context(), c.ChatID(), c.Message.ReplyToMessage.MessageID)
	if tid == 0 {
		return false
	}
	unlock, ok := s.lockTicket(c.Context(), tid)
	if !ok {
		_, _ = c.ReplyText("خطای موقت؛ دوباره تلاش کنید.")
		return true
	}
	t, err := s.Get(c.Context(), tid)
	if err != nil || t == nil {
		unlock()
		_, _ = c.ReplyText("تیکت پیدا نشد.")
		return true
	}
	if t.Status == StatusClosed {
		unlock()
		_, _ = c.ReplyText(fmt.Sprintf("تیکت #%d قبلاً بسته شده است.", t.ID))
		return true
	}
	var prevNotices []AgentMsg
	if t.AssignedTo == 0 && c.UserID() != 0 {
		t.AssignedTo = c.UserID()
		prevNotices = t.NoticeMsgs
		t.NoticeMsgs = nil
	}
	t.Status = StatusWaiting
	_ = s.saveTicket(c.Context(), t)
	unlock()

	if len(prevNotices) > 0 {
		s.editNotices(c.Context(), prevNotices, c.ChatID(), 0, fmt.Sprintf("📩 تیکت #%d (کاربر %d)\n✅ توسط اپراتور %d پذیرفته شد.", t.ID, t.User, t.AssignedTo))
	}

	var sendErr error
	if c.Message.Kind() == gobale.KindText {
		_, sendErr = s.bot.Send(t.Chat).Context(c.Context()).
			Text(fmt.Sprintf("💬 پاسخ پشتیبانی (تیکت #%d):\n{sep}\n%s", t.ID, c.Text())).Go()
	} else {
		_, sendErr = s.bot.Send(t.Chat).Context(c.Context()).
			Text(fmt.Sprintf("💬 پاسخ پشتیبانی (تیکت #%d):", t.ID)).Go()
		if sendErr == nil {
			_, sendErr = c.CopyTo(t.Chat).Go()
		}
	}
	if sendErr != nil {
		_, _ = c.ReplyText("ارسال به کاربر ممکن نشد: " + sendErr.Error())
		return true
	}
	_, _ = c.ReplyText(fmt.Sprintf("پاسخ روی تیکت #%d ارسال شد ✅", t.ID))
	if s.cfg.OnReply != nil {
		s.cfg.OnReply(t, true, c)
	}
	return true
}

// Claim assigns an unassigned ticket to agentID; returns ErrAlreadyClaimed if another agent already owns it.
// On success, the returned Ticket still carries any previous unassigned NoticeMsgs so callers can update them.
func (s *Support) Claim(ctx context.Context, ticketID, agentID int64) (*Ticket, error) {
	unlock, ok := s.lockTicket(ctx, ticketID)
	if !ok {
		return nil, ErrLockTimeout
	}
	defer unlock()
	t, err := s.Get(ctx, ticketID)
	if err != nil || t == nil {
		return nil, err
	}
	if t.Status == StatusClosed {
		return t, ErrTicketClosed
	}
	if t.AssignedTo != 0 && t.AssignedTo != agentID {
		return t, ErrAlreadyClaimed
	}
	prevNotices := t.NoticeMsgs
	t.AssignedTo = agentID
	t.NoticeMsgs = nil
	if err := s.saveTicket(ctx, t); err != nil {
		return nil, err
	}
	out := *t
	out.NoticeMsgs = prevNotices
	return &out, nil
}

// Assign assigns ticketID to agentID (used for explicit transfers)
func (s *Support) Assign(ctx context.Context, ticketID, agentID int64) (*Ticket, error) {
	unlock, ok := s.lockTicket(ctx, ticketID)
	if !ok {
		return nil, ErrLockTimeout
	}
	defer unlock()
	t, err := s.Get(ctx, ticketID)
	if err != nil || t == nil {
		return nil, err
	}
	if t.Status == StatusClosed {
		return t, ErrTicketClosed
	}
	t.AssignedTo = agentID
	t.NoticeMsgs = nil
	return t, s.saveTicket(ctx, t)
}

// Close closes ticketID and clears the customer's active ticket pointer
func (s *Support) Close(ctx context.Context, ticketID, closedBy int64) (*Ticket, error) {
	return s.closeWithCtx(ctx, ticketID, closedBy, nil)
}

func (s *Support) closeWithCtx(ctx context.Context, ticketID, closedBy int64, c *gobale.Ctx) (*Ticket, error) {
	unlock, ok := s.lockTicket(ctx, ticketID)
	if !ok {
		return nil, ErrLockTimeout
	}
	t, err := s.Get(ctx, ticketID)
	if err != nil || t == nil {
		unlock()
		return nil, err
	}
	if t.Status == StatusClosed {
		unlock()
		return t, nil
	}
	prevNotices := t.NoticeMsgs
	t.Status = StatusClosed
	t.NoticeMsgs = nil
	if err := s.saveTicket(ctx, t); err != nil {
		unlock()
		return nil, err
	}
	unlock()

	if unlockU, lockedU := s.lockUser(ctx, t.User); lockedU {
		if cur, _ := s.ActiveOf(ctx, t.User); cur == t.ID {
			_ = s.setActive(ctx, t.User, 0)
		}
		unlockU()
	}

	var skipChat, skipMsg int64
	if c != nil && c.Message != nil {
		skipChat, skipMsg = c.ChatID(), c.Message.MessageID
	}
	if len(prevNotices) > 0 {
		s.editNotices(ctx, prevNotices, skipChat, skipMsg, fmt.Sprintf("✅ تیکت #%d بسته شد.", t.ID))
	}

	_, _ = s.bot.Send(t.Chat).Context(ctx).Text(fmt.Sprintf("🔒 تیکت #%d بسته شد.", t.ID)).Go()
	if s.cfg.OnClose != nil {
		s.cfg.OnClose(t, closedBy, c)
	}
	return t, nil
}

// Middleware intercepts operator replies to ticket messages so they work even if the bot defines custom routes
func (s *Support) Middleware() gobale.Handler {
	return func(c *gobale.Ctx) {
		if c.Callback == nil && s.tryAgentReply(c) {
			c.Abort()
			return
		}
		c.Next()
	}
}

// Mount registers callback routes for claim/transfer/close, the agent-reply middleware, and (when AutoOpen is set) Msg()
func (s *Support) Mount() *Support {
	s.bot.On().Use(s.Middleware())

	s.bot.On().Callback("sp.claim:{id}").Do(func(c *gobale.Ctx) {
		if !s.IsAgent(c.UserID()) && c.ChatID() != s.cfg.SupportGroup {
			_ = c.Alert("دسترسی ندارید.")
			return
		}
		tid := c.ParamInt64("id")
		t, err := s.Claim(c.Context(), tid, c.UserID())
		if errors.Is(err, ErrAlreadyClaimed) && t != nil {
			_ = c.Alert(fmt.Sprintf("این تیکت قبلاً توسط اپراتور %d پذیرفته شده است.", t.AssignedTo))
			return
		}
		if errors.Is(err, ErrTicketClosed) {
			_ = c.Alert(fmt.Sprintf("تیکت #%d قبلاً بسته شده است.", tid))
			return
		}
		if err != nil || t == nil {
			_ = c.Alert("پذیرش تیکت ممکن نشد.")
			return
		}
		_ = c.Toast(fmt.Sprintf("تیکت #%d به شما اختصاص یافت.", t.ID))
		edit := c.Edit().Text(fmt.Sprintf("📩 تیکت #%d (کاربر %d)\n👤 مسئول: %s", t.ID, t.User, c.From().FullName()))
		for _, r := range s.ticketButtons(t) {
			if row, ok := r.(gobale.Row); ok {
				edit.Buttons(row...)
			}
		}
		_, _ = edit.Go()

		if len(t.NoticeMsgs) > 0 {
			var curMsgID int64
			if c.Message != nil {
				curMsgID = c.Message.MessageID
			}
			s.editNotices(c.Context(), t.NoticeMsgs, c.ChatID(), curMsgID,
				fmt.Sprintf("📩 تیکت #%d (کاربر %d)\n✅ توسط %s پذیرفته شد.", t.ID, t.User, c.From().FullName()))
		}
	})

	s.bot.On().Callback("sp.xfer:{id}").Do(func(c *gobale.Ctx) {
		if !s.IsAgent(c.UserID()) && c.ChatID() != s.cfg.SupportGroup {
			_ = c.Alert("دسترسی ندارید.")
			return
		}
		tid := c.ParamInt64("id")
		var btns []any
		for _, ag := range s.Agents() {
			if ag != c.UserID() {
				btns = append(btns, gobale.Btn("اپراتور "+strconv.FormatInt(ag, 10)).Data(gobale.CB("sp.to", tid, ag)))
			}
		}
		if len(btns) == 0 {
			_ = c.Alert("اپراتور دیگری برای ارجاع ثبت نشده است.")
			return
		}
		_, _ = c.Edit().Text(fmt.Sprintf("ارجاع تیکت #%d به:", tid)).Grid(2, btns...).Go()
	})

	s.bot.On().Callback("sp.to:{id}:{agent}").Do(func(c *gobale.Ctx) {
		if !s.IsAgent(c.UserID()) && c.ChatID() != s.cfg.SupportGroup {
			_ = c.Alert("دسترسی ندارید.")
			return
		}
		tid, agent := c.ParamInt64("id"), c.ParamInt64("agent")
		t, err := s.Assign(c.Context(), tid, agent)
		if err != nil || t == nil {
			_ = c.Alert("ارجاع ممکن نشد.")
			return
		}
		_ = c.Toast("تیکت ارجاع شد.")
		_, _ = c.Edit().Text(fmt.Sprintf("🔄 تیکت #%d به اپراتور %d ارجاع شد.", t.ID, agent)).ClearButtons().Go()
		if note, err := s.bot.Send(agent).Context(c.Context()).
			Text(fmt.Sprintf("📩 تیکت #%d (کاربر %d) به شما ارجاع شد.", t.ID, t.User)).
			Buttons(gobale.Btn("✅ بستن تیکت").Data(gobale.CB("sp.close", t.ID)).Danger()).Go(); err == nil && note != nil {
			s.linkMsg(c.Context(), agent, note.MessageID, t.ID)
		}
	})

	s.bot.On().Callback("sp.close:{id}").Do(func(c *gobale.Ctx) {
		tid := c.ParamInt64("id")
		t, err := s.Get(c.Context(), tid)
		if err != nil || t == nil {
			_ = c.Alert("تیکت پیدا نشد.")
			return
		}
		if !s.IsAgent(c.UserID()) && c.ChatID() != s.cfg.SupportGroup && c.UserID() != t.User {
			_ = c.Alert("دسترسی ندارید.")
			return
		}
		if _, err := s.closeWithCtx(c.Context(), tid, c.UserID(), c); err != nil {
			_ = c.Alert("بستن تیکت ممکن نشد.")
			return
		}
		_ = c.Toast("تیکت بسته شد.")
		_, _ = c.Edit().Text(fmt.Sprintf("✅ تیکت #%d بسته شد.", tid)).ClearButtons().Go()
	})

	if s.cfg.AutoOpen {
		s.bot.On().Msg().Do(s.Handle)
	}
	return s
}
