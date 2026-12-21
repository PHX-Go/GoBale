// Advanced bot combining dynamic conversations, media-group aggregation, referrals,
// multi-agent support tickets, multi-select widgets, scheduled reminders and metrics.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	gobale "github.com/PHX-Go/GoBale"
	"github.com/PHX-Go/GoBale/x/conv"
	"github.com/PHX-Go/GoBale/x/obs"
	"github.com/PHX-Go/GoBale/x/referral"
	"github.com/PHX-Go/GoBale/x/schedule"
	"github.com/PHX-Go/GoBale/x/support"
	"github.com/PHX-Go/GoBale/x/users"
	"github.com/PHX-Go/GoBale/x/widgets"
)

func main() {
	gobale.LoadEnv()
	owner, _ := strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)

	metrics := obs.New()
	bot := gobale.New(os.Getenv("BOT_TOKEN")).
		Owner(owner).
		Observer(metrics).
		OnError(obs.NewReporter(owner).OnError).
		AutoCommands().
		ChatRate(1, 3).
		MustGo()
	metrics.Attach(bot)

	reg := users.New(bot)
	bot.On().Use(
		reg.Track(),
		gobale.CallbackDebounce(time.Second, "در حال پردازش..."),
		gobale.CollectMediaGroup(400*time.Millisecond, func(c *gobale.Ctx, msgs []*gobale.Message) {
			_, _ = c.Reply().Textf("آلبوم شما با %d آیتم یکجا دریافت شد ✅", len(msgs)).Go()
		}),
	)

	cm := conv.New().Mount(bot)
	sup := support.New(bot, support.Config{Agents: []int64{owner}, AllowOwners: true}).Mount()

	sched := schedule.New(bot).Attach()
	sched.Handle("remind", func(ctx context.Context, payload string) {
		chatID, _ := strconv.ParseInt(payload, 10, 64)
		if chatID != 0 {
			_, _ = bot.Send(chatID).Context(ctx).Text("⏰ یادآوری: سفارش خود را بررسی کنید.").Go()
		}
	})

	ref := referral.New(bot).OnJoin(func(c *gobale.Ctx, inviterID int64) {
		_, _ = bot.Send(inviterID).Text("🎉 یک کاربر جدید با لینک دعوت شما عضو شد!").Go()
	})

	cats := widgets.MultiSelect("cats", "اخبار|news", "تخفیف|deals", "آموزش|edu").
		Cols(3).
		Min(1).
		Title("دسته‌های موردعلاقه را انتخاب کنید:").
		OnDone(func(c *gobale.Ctx, sel []string) {
			_, _ = c.Edit().Text("انتخاب شد: " + strings.Join(sel, "، ")).ClearButtons().Go()
		}).
		Mount(bot)

	home := func(c *gobale.Ctx) {
		_, _ = c.Show("سلام "+c.From().FullName()+"\n{sep}\nیک بخش را انتخاب کنید:",
			gobale.Row{"🛍 ثبت سفارش پویا", "open:order", "🏷 علاقه‌مندی‌ها", "open:cats"},
			gobale.Row{"🔗 لینک دعوت", "open:invite"},
		)
	}

	ref.Mount(home)
	bot.On().Cmd("start").Desc("منوی اصلی").Do(home)

	startOrder := func(c *gobale.Ctx) {
		cm.Start(c, func(s *conv.Session) {
			_, _ = s.Say("نام کالا را بنویسید:")
			item, err := s.AskText(2 * time.Minute)
			if err != nil {
				return
			}
			_, _ = s.Say("تعداد؟")
			qty, err := s.AskInt(2 * time.Minute)
			if err != nil {
				return
			}
			_, _ = sched.After(10*time.Minute, "remind", strconv.FormatInt(s.ChatID(), 10))
			_, _ = s.Say(fmt.Sprintf("✅ سفارش %d عدد «%s» ثبت شد.", qty, item))
		})
	}

	bot.On().Cmd("order").Desc("ثبت سفارش").Do(startOrder)
	bot.On().Callback("open:order").Do(startOrder)

	bot.On().Cmd("cats").Desc("انتخاب دسته‌ها").Do(func(c *gobale.Ctx) { cats.Show(c) })
	bot.On().Callback("open:cats").Do(func(c *gobale.Ctx) { cats.Show(c) })

	showInvite := func(c *gobale.Ctx) {
		st, _ := ref.Stats(c.Context(), c.UserID())
		_, _ = c.Show(fmt.Sprintf("🔗 لینک دعوت شما:\n%s\n{sep}\nتعداد دعوت‌های موفق: %d", ref.Link(c.UserID()), st.Count))
	}
	bot.On().Cmd("invite").Desc("دعوت دوستان").Do(showInvite)
	bot.On().Callback("open:invite").Do(showInvite)

	bot.On().Cmd("ai").Desc("پاسخ طولانی با نشانگر تایپ").Do(func(c *gobale.Ctx) {
		c.WithTyping(func() {
			time.Sleep(2 * time.Second)
			_, _ = c.ReplyText("پردازش انجام شد ✅")
		})
	})

	bot.On().UnknownCallback().Do(func(c *gobale.Ctx) {
		_ = c.Alert("این دکمه منقضی شده است؛ لطفاً /start را بزنید.")
	})

	// Plain private messages and operator replies go to the ticketing system
	bot.On().Msg().Do(sup.Handle)

	go func() { _ = http.ListenAndServe("127.0.0.1:9090", metrics.Handler()) }()

	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
