package main

var common = map[string]string{
	"go.mod": `module [[.Module]]

go 1.26
[[if .Replace]]
require github.com/PHX-Go/GoBale/v2 v2.0.0

replace github.com/PHX-Go/GoBale/v2 => [[.Replace]]
[[end]]`,
	".gitignore":   ".env\nsessions.json\n*.exe\n",
	".env.example": "BOT_TOKEN=123456789:PUT_YOUR_TOKEN_HERE\nOWNER_ID=\nWALLET_TOKEN=\n",
	"Dockerfile": `FROM golang:1.26 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /bot .

FROM gcr.io/distroless/static
COPY --from=build /bot /bot
ENTRYPOINT ["/bot"]
`,
	"README.md": "# [[.Name]]\n\nBale bot built with [GoBale](https://github.com/PHX-Go/GoBale).\n\n```\ncp .env.example .env   # set BOT_TOKEN\ngo run .\ngo test ./...\n```\n",
}

func with(extra map[string]string) map[string]string {
	m := map[string]string{}
	for k, v := range common {
		m[k] = v
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

var templates = map[string]map[string]string{
	"basic": with(map[string]string{
		"main.go": `package main

import (
	"os"
	"strconv"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/x/flow"
	"github.com/PHX-Go/GoBale/v2/x/users"
)

func newBot() *gobale.Bot {
	owner, _ := strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)
	bot := gobale.New(os.Getenv("BOT_TOKEN")).AutoCommands().Owner(owner).MustGo()
	register(bot)
	return bot
}

func register(bot *gobale.Bot) {
	reg := users.New(bot)
	bot.On().Use(reg.Track())

	home := func(c *gobale.Ctx) {
		c.Show("سلام "+c.From().FullName()+"\n{sep}\nچه کاری انجام دهم؟", gobale.Row{"ثبت نظر", "feedback", "درباره", "about"})
	}
	bot.On().Cmd("start").Desc("شروع کار").Do(home)
	bot.On().Callback("home").Do(home)
	bot.On().Callback("about").Do(func(c *gobale.Ctx) { c.Show("ساخته‌شده با GoBale", "بازگشت", "home") })

	fb := flow.New("feedback").
		Text("text", "نظر خود را بنویسید:").Min(5).
		Choice("score", "امتیاز شما؟", "عالی|5", "خوب|4", "متوسط|3", "ضعیف|2").
		Confirm("ارسال شود؟").
		Done(func(c *gobale.Ctx, d flow.Data) { c.Say("ممنون! 🙏") }).
		Mount(bot)
	bot.On().Callback("feedback").Do(func(c *gobale.Ctx) { fb.Start(c) })
}

func main() {
	gobale.LoadEnv()
	if err := newBot().Run().Polling().Go(); err != nil {
		panic(err)
	}
}
`,
		"main_test.go": `package main

import (
	"testing"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
)

func TestStartShowsMenu(t *testing.T) {
	tt := gobaletest.New(t)
	register(tt.Bot)
	tt.User(1).Name("علی").Says("/start")
	tt.ExpectText(1, "سلام علی")
	_ = gobale.ChatPrivate
}
`,
	}),
	"support": with(map[string]string{
		"main.go": `package main

import (
	"os"
	"strconv"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// ticketNS keeps "owner message id -> customer id" so replies find their way back
var ticketNS = gobale.Namespace(100)

func register(bot *gobale.Bot, owner int64) {
	bot.On().Cmd("start").Desc("شروع").Do(func(c *gobale.Ctx) {
		c.Say("سلام! پیام خود را بفرستید تا به پشتیبانی برسد.")
	})
	// one Msg() route serves every plain message, so branch inside it
	bot.On().Msg().Do(func(c *gobale.Ctx) {
		switch {
		case c.UserID() == owner && c.Message.ReplyToMessage != nil:
			replyToCustomer(bot, c)
		case c.IsPrivate() && c.UserID() != owner:
			forwardToOwner(bot, c, owner)
		}
	})
}

// customer -> owner
func forwardToOwner(bot *gobale.Bot, c *gobale.Ctx, owner int64) {
	head := "📩 " + c.From().FullName() + " (" + strconv.FormatInt(c.UserID(), 10) + ")"
	note, err := bot.Send(owner).Text(head).Go()
	if err != nil {
		c.Say("ارسال نشد؛ بعداً تلاش کنید.")
		return
	}
	fwd, err := bot.Send(owner).Copy(c.ChatID(), c.Message.MessageID).Go()
	if err == nil && fwd != nil {
		for _, id := range []int64{note.MessageID, fwd.MessageID} {
			_ = bot.Store().Save(c.Context(), gobale.SessionKey{Chat: ticketNS, User: id}, &gobale.SessionData{State: strconv.FormatInt(c.UserID(), 10)})
		}
	}
	c.Say("✅ پیام شما ثبت شد.")
}

// owner replies to a ticket message -> customer
func replyToCustomer(bot *gobale.Bot, c *gobale.Ctx) {
	d, _ := bot.Store().Load(c.Context(), gobale.SessionKey{Chat: ticketNS, User: c.Message.ReplyToMessage.MessageID})
	if d == nil {
		c.Say("این پیام به هیچ تیکتی وصل نیست.")
		return
	}
	to, _ := strconv.ParseInt(d.State, 10, 64)
	if _, err := bot.Send(to).Text("💬 پاسخ پشتیبانی:\n{sep}\n" + c.Text()).Go(); err != nil {
		c.Say("ارسال به مشتری ممکن نیست: " + err.Error())
		return
	}
	c.Say("ارسال شد ✅")
}

func main() {
	gobale.LoadEnv()
	owner, _ := strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)
	if owner == 0 {
		panic("OWNER_ID is required for the support template")
	}
	bot := gobale.New(os.Getenv("BOT_TOKEN")).AutoCommands().Owner(owner).MustGo()
	register(bot, owner)
	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
`,
		"main_test.go": `package main

import (
	"testing"

	"github.com/PHX-Go/GoBale/v2/gobaletest"
)

func TestTicketRoundTrip(t *testing.T) {
	tt := gobaletest.New(t)
	register(tt.Bot, 99)
	tt.User(5).Says("سلام، سفارشم کجاست؟")
	tt.ExpectText(5, "ثبت شد")
	tt.ExpectText(99, "(5)")
	ticket := tt.Last(99)
	owner := tt.User(99)
	owner.Sends(replyTo(ticket.ID, "در راه است"))
	tt.ExpectText(5, "در راه است")
}
`,
		"helpers_test.go": `package main

import gobale "github.com/PHX-Go/GoBale/v2"

func replyTo(id int64, text string) *gobale.Update {
	return &gobale.Update{Message: &gobale.Message{
		MessageID: 1000, Text: text, Chat: gobale.Chat{ID: 99, Type: "private"}, From: &gobale.User{ID: 99},
		ReplyToMessage: &gobale.Message{MessageID: id, Chat: gobale.Chat{ID: 99, Type: "private"}},
	}}
}
`,
	}),
	"shop": with(map[string]string{
		"main.go": `package main

import (
	"fmt"
	"os"
	"strconv"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/x/fa"
	"github.com/PHX-Go/GoBale/v2/x/orders"
	"github.com/PHX-Go/GoBale/v2/x/pager"
)

type product struct {
	ID    int
	Title string
	Price int64
}

var catalog = []product{{1, "اشتراک ماهانه", 50000}, {2, "اشتراک سه‌ماهه", 130000}, {3, "اشتراک سالانه", 450000}}

func find(id int) (product, bool) {
	for _, p := range catalog {
		if p.ID == id {
			return p, true
		}
	}
	return product{}, false
}

func register(bot *gobale.Bot, owner int64, walletToken string) {
	var items []pager.Item
	for _, p := range catalog {
		items = append(items, pager.Item{Label: p.Title + " - " + fa.Money(p.Price), Data: gobale.CB("p", p.ID)})
	}
	list := pager.New("shop", pager.FromSlice(items)).PageSize(5).
		Title(func(page, pages, total int) string { return "🛒 فروشگاه\n{sep}\nمحصول را انتخاب کنید:" }).Mount(bot)

	shop := orders.New(bot, orders.Config{
		ProviderToken: walletToken,
		OnPaid: func(o *orders.Order, c *gobale.Ctx) {
			bot.Send(o.Chat).Text("✅ پرداخت موفق بود: " + o.Title).Go()
			if owner != 0 {
				bot.Send(owner).Text(fmt.Sprintf("💰 سفارش %d از کاربر %d: %s", o.ID, o.User, o.Title)).Go()
			}
		},
	}).Mount()

	bot.On().Cmd("start", "shop").Desc("فروشگاه").Do(func(c *gobale.Ctx) { list.Show(c) })
	bot.On().Callback("p:{id}").Do(func(c *gobale.Ctx) {
		p, ok := find(c.ParamInt("id"))
		if !ok {
			_ = c.Alert("محصول پیدا نشد")
			return
		}
		c.Show(p.Title+"\n{sep}\nقیمت: "+fa.Money(p.Price)+" ریال", gobale.Row{gobale.Btn("پرداخت").Data(gobale.CB("buy", p.ID)).Success(), gobale.Btn("بازگشت").Data("pg.shop:1")})
	})
	bot.On().Callback("buy:{id}").Do(func(c *gobale.Ctx) {
		p, ok := find(c.ParamInt("id"))
		if !ok {
			return
		}
		if _, err := shop.Checkout(c, p.Title, "خرید "+p.Title, p.Price, map[string]string{"product": strconv.Itoa(p.ID)}); err != nil {
			c.Log().Error("checkout failed", "err", err)
			_ = c.Alert("ایجاد فاکتور ممکن نشد")
		}
	})
}

func main() {
	gobale.LoadEnv()
	owner, _ := strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)
	bot := gobale.New(os.Getenv("BOT_TOKEN")).AutoCommands().Owner(owner).MustGo()
	token := os.Getenv("WALLET_TOKEN")
	if token == "" {
		token = gobale.TestWalletToken
	}
	register(bot, owner, token)
	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
`,
		"main_test.go": `package main

import (
	"testing"

	"github.com/PHX-Go/GoBale/v2/gobaletest"
)

func TestBuyFlow(t *testing.T) {
	tt := gobaletest.New(t)
	register(tt.Bot, 99, "WALLET-TEST-1111111111111111")
	u := tt.User(5).Says("/shop").Presses("p:2").Presses("buy:2")
	calls := tt.Calls("sendInvoice")
	if len(calls) != 1 {
		t.Fatalf("invoice calls: %d", len(calls))
	}
	u.Pays(calls[0].Params["payload"].(string), 130000)
	tt.ExpectText(5, "پرداخت موفق بود")
	tt.ExpectText(99, "سفارش")
}
`,
	}),
}
