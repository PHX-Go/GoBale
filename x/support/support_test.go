package support_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale"
	"github.com/PHX-Go/GoBale/gobaletest"
	"github.com/PHX-Go/GoBale/x/support"
)

func replyIn(chat, user, replyMsgID int64, text string) *gobale.Update {
	ctype := gobale.ChatPrivate
	if chat < 0 {
		ctype = gobale.ChatGroup
	}
	return &gobale.Update{Message: &gobale.Message{
		MessageID: 9000,
		Text:      text,
		Chat:      gobale.Chat{ID: chat, Type: ctype},
		From:      &gobale.User{ID: user, FirstName: "Agent"},
		ReplyToMessage: &gobale.Message{
			MessageID: replyMsgID,
			Chat:      gobale.Chat{ID: chat, Type: ctype},
		},
	}}
}

func TestMultiAgentClaimTransferReplyAndClose(t *testing.T) {
	tt := gobaletest.New(t)
	var opened, closed int
	var closeCtx *gobale.Ctx
	sup := support.New(tt.Bot, support.Config{
		Agents:   []int64{10, 20},
		AutoOpen: true,
		OnOpen:   func(tk *support.Ticket, c *gobale.Ctx) { opened++ },
		OnClose:  func(tk *support.Ticket, by int64, c *gobale.Ctx) { closed++; closeCtx = c },
	}).Mount()

	ctx := context.Background()

	// customer opens ticket #1 -> both agents 10 and 20 receive it
	tt.User(5).Name("علی").Says("مشکل پرداخت دارم")
	tt.ExpectText(5, "تیکت #1")
	tt.ExpectText(10, "تیکت #1")
	tt.ExpectText(20, "تیکت #1")

	// agent 10 claims then transfers to agent 20
	ag10 := tt.User(10).Name("اپراتور۱۰")
	ag10.Presses("sp.claim:1").Presses("sp.xfer:1").Presses("sp.to:1:20")
	tk, err := sup.Get(ctx, 1)
	if err != nil || tk.AssignedTo != 20 || tk.Status != support.StatusOpen {
		t.Fatalf("unexpected ticket after transfer: %+v %v", tk, err)
	}
	tt.ExpectText(20, "ارجاع شد")

	// follow-up message from customer goes only to assigned agent 20
	before10 := len(tt.Chat(10))
	tt.User(5).Says("شماره پیگیری ۱۲۳")
	if len(tt.Chat(10)) != before10 {
		t.Fatal("unassigned agent must not receive follow-up after assignment")
	}
	tt.ExpectText(20, "تیکت #1")

	// agent 20 replies -> customer gets reply and ticket moves to waiting
	ticketMsgID := tt.Last(20).ID
	ag20 := tt.User(20)
	ag20.Sends(replyIn(20, 20, ticketMsgID, "بررسی شد"))
	tt.ExpectText(5, "بررسی شد")
	tt.ExpectText(20, "ارسال شد")
	if tk, _ = sup.Get(ctx, 1); tk.Status != support.StatusWaiting {
		t.Fatalf("want waiting, got %s", tk.Status)
	}

	// agent 20 closes ticket #1
	ag20.Presses("sp.close:1")
	tt.ExpectText(5, "بسته شد")
	if closeCtx == nil || closeCtx.UserID() != 20 {
		t.Fatalf("OnClose must receive callback ctx from sp.close, got %+v", closeCtx)
	}
	if tk, _ = sup.Get(ctx, 1); tk.Status != support.StatusClosed {
		t.Fatalf("want closed, got %s", tk.Status)
	}
	if active, _ := sup.ActiveOf(ctx, 5); active != 0 {
		t.Fatalf("active ticket must be cleared, got %d", active)
	}

	// replying to a closed ticket is refused
	ag20.Sends(replyIn(20, 20, ticketMsgID, "دوباره"))
	tt.ExpectText(20, "قبلاً بسته شده است")

	// new message from customer creates ticket #2
	tt.User(5).Says("سوال جدید")
	tt.ExpectText(5, "تیکت #2")
	if opened != 2 || closed != 1 {
		t.Fatalf("opened=%d closed=%d", opened, closed)
	}
}

func TestClaimPreventsStealingAndEditsOtherAgents(t *testing.T) {
	tt := gobaletest.New(t)
	sup := support.New(tt.Bot, support.Config{
		Agents:   []int64{10, 20},
		AutoOpen: true,
	}).Mount()

	ctx := context.Background()
	tt.User(5).Name("سارا").Says("نیاز به راهنمایی")

	// capture agent 20's original notice message id before agent 10 claims
	var msg20ID int64
	for _, m := range tt.Chat(20) {
		if m.HasButton("sp.claim:1") {
			msg20ID = m.ID
			break
		}
	}
	if msg20ID == 0 {
		t.Fatal("agent 20 must have a claim button")
	}

	tt.User(10).Name("رضا").Presses("sp.claim:1")

	// agent 20's notice must be edited to clear the claim button
	for _, m := range tt.Chat(20) {
		if m.ID == msg20ID {
			if m.HasButton("sp.claim:1") || !m.Edited || !strings.Contains(m.Text, "پذیرفته شد") {
				t.Fatalf("agent 20 message should be edited and cleared: %+v", m)
			}
		}
	}

	// programmatic Claim by agent 20 must fail with ErrAlreadyClaimed
	if tk, err := sup.Claim(ctx, 1, 20); !errors.Is(err, support.ErrAlreadyClaimed) || tk == nil || tk.AssignedTo != 10 {
		t.Fatalf("expected ErrAlreadyClaimed keeping owner 10, got tk=%+v err=%v", tk, err)
	}

	// stale callback tap from agent 20 must show alert and must not steal ticket
	tt.Reset()
	tt.User(20).Sends(&gobale.Update{CallbackQuery: &gobale.CallbackQuery{
		ID: "2stale", From: gobale.User{ID: 20, FirstName: "Agent20"}, Data: "sp.claim:1",
		Message: &gobale.Message{MessageID: msg20ID, Chat: gobale.Chat{ID: 20, Type: gobale.ChatPrivate}},
	}})
	toasts := tt.Toasts()
	if len(toasts) != 1 || !strings.Contains(toasts[0], "قبلاً توسط اپراتور 10") {
		t.Fatalf("expected already-claimed alert, got %v", toasts)
	}
	if tk, _ := sup.Get(ctx, 1); tk.AssignedTo != 10 {
		t.Fatalf("ticket must still belong to 10, got %d", tk.AssignedTo)
	}
}

func TestSupportGroupAndList(t *testing.T) {
	tt := gobaletest.New(t)
	sup := support.New(tt.Bot, support.Config{
		SupportGroup: -500,
		AutoOpen:     true,
	}).Mount()

	sup.AddAgent(30)
	sup.AddAgent(40)
	sup.RemoveAgent(40)
	if ags := sup.Agents(); len(ags) != 1 || ags[0] != 30 {
		t.Fatalf("agents=%v", ags)
	}

	tt.User(7).Says("سلام پشتیبانی")
	tt.ExpectText(-500, "تیکت #1")
	msgID := tt.Last(-500).ID
	tt.User(30).InGroup(-500).Sends(replyIn(-500, 30, msgID, "در خدمتم"))
	tt.ExpectText(7, "در خدمتم")

	waiting, err := sup.List(context.Background(), support.StatusWaiting)
	if err != nil || len(waiting) != 1 || waiting[0].ID != 1 {
		t.Fatalf("list=%+v err=%v", waiting, err)
	}
}

type lockingStore struct {
	*gobale.MemoryStore
	mu     sync.Mutex
	seen   []string
	active int
}

func (l *lockingStore) Acquire(_ context.Context, key string, _ time.Duration) (func(), bool, error) {
	l.mu.Lock()
	l.seen = append(l.seen, key)
	l.active++
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.active--
			l.mu.Unlock()
		})
	}, true, nil
}

func TestDistributedLockerIsUsed(t *testing.T) {
	ls := &lockingStore{MemoryStore: gobale.NewMemoryStore(0)}
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Store(ls) })
	sup := support.New(tt.Bot, support.Config{
		Agents:   []int64{10},
		AutoOpen: true,
	}).Mount()

	tt.User(5).Says("سلام")
	tt.User(10).Presses("sp.claim:1")

	ls.mu.Lock()
	joined := strings.Join(ls.seen, "|")
	active := ls.active
	ls.mu.Unlock()
	if active != 0 {
		t.Fatalf("leaked %d locks", active)
	}
	for _, want := range []string{"support:user:5", "support:seq", "support:ticket:1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected lock %q in %q", want, joined)
		}
	}
	_ = sup
}
