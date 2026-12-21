package conv_test

import (
	"errors"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale"
	"github.com/PHX-Go/GoBale/gobaletest"
	"github.com/PHX-Go/GoBale/x/conv"
)

func waitUntil(t *testing.T, what string, fn func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if fn() {
			return
		}
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestDynamicConversationFlow(t *testing.T) {
	tt := gobaletest.New(t)
	cm := conv.New().Mount(tt.Bot)

	var resultName string
	var resultQty int64
	var gotPhoto bool

	tt.Bot.On().Cmd("order").Do(func(c *gobale.Ctx) {
		cm.Start(c, func(s *conv.Session) {
			_, _ = s.Say("نام کالا؟")
			name, err := s.AskText(time.Minute)
			if err != nil {
				return
			}
			_, _ = s.Say("تعداد؟")
			qty, err := s.AskInt(time.Minute)
			if err != nil {
				return
			}
			if qty >= 5 {
				_, _ = s.Say("برای سفارش عمده تصویر بفرستید:")
				pctx, err := s.AskPhoto(time.Minute)
				if err != nil {
					return
				}
				gotPhoto = len(pctx.Message.Photo) > 0
			}
			_, _ = s.Say("تأیید شود؟", "بله", "ord:yes", "خیر", "ord:no")
			cb, err := s.AskCallback("ord:", time.Minute)
			if err != nil {
				return
			}
			if cb.CallbackData() == "ord:yes" {
				cb.Session().Set("last_item", name)
				_ = cb.Toast("ثبت شد")
				resultName, resultQty = name, qty
				_, _ = s.Say("سفارش ثبت شد ✅")
			}
		})
	})
	tt.Bot.On().Msg().Do(func(c *gobale.Ctx) {
		_, _ = c.Say("normal:" + c.Text())
	})

	u := tt.User(1).Says("/order")
	tt.ExpectText(1, "نام کالا؟")

	u.Says("کتاب")
	tt.ExpectText(1, "تعداد؟")

	u.Says("نه عدد") // triggers retry
	tt.ExpectText(1, "عدد صحیح")

	u.Says("۵") // Persian digit >= 5 -> triggers AskPhoto branch
	tt.ExpectText(1, "تصویر بفرستید")

	u.Says("متن اشتباه") // triggers AskPhoto retry
	tt.ExpectText(1, "یک تصویر ارسال کنید")

	u.SaysPhoto("file123", "")
	tt.ExpectText(1, "تأیید شود؟")

	u.Presses("ord:yes")
	tt.ExpectText(1, "سفارش ثبت شد")

	waitUntil(t, "conversation cleanup", func() bool { return cm.Active() == 0 })
	if resultName != "کتاب" || resultQty != 5 || !gotPhoto {
		t.Fatalf("got name=%q qty=%d photo=%v", resultName, resultQty, gotPhoto)
	}
	if toasts := tt.Toasts(); len(toasts) != 1 || toasts[0] != "ثبت شد" {
		t.Fatalf("toasts: %v", toasts)
	}

	// after finishing, messages reach normal routes again
	tt.Reset()
	u.Says("سلام")
	tt.ExpectText(1, "normal:سلام")
}

func TestCancelAndTimeout(t *testing.T) {
	tt := gobaletest.New(t)
	cm := conv.New().Mount(tt.Bot)

	var gotErr error
	tt.Bot.On().Cmd("ask").Do(func(c *gobale.Ctx) {
		cm.Start(c, func(s *conv.Session) {
			_, _ = s.Say("بفرستید:")
			_, err := s.AskText(50 * time.Millisecond)
			gotErr = err
			if errors.Is(err, conv.ErrTimeout) {
				_, _ = s.Say("مهلت تمام شد")
			}
		})
	})

	// cancel mid-conversation
	u := tt.User(2).Says("/ask")
	if cm.Active() != 1 {
		t.Fatalf("active=%d", cm.Active())
	}
	u.Says("/cancel")
	tt.ExpectText(2, "عملیات لغو شد")
	waitUntil(t, "cancelled cleanup", func() bool { return cm.Active() == 0 })
	if !errors.Is(gotErr, conv.ErrCancelled) {
		t.Fatalf("want ErrCancelled, got %v", gotErr)
	}

	// timeout expiration
	tt.Reset()
	gotErr = nil
	tt.User(3).Says("/ask")
	waitUntil(t, "timeout cleanup", func() bool { return cm.Active() == 0 })
	tt.ExpectText(3, "مهلت تمام شد")
	if !errors.Is(gotErr, conv.ErrTimeout) {
		t.Fatalf("want ErrTimeout, got %v", gotErr)
	}
}
