// Fleet runs multiple bots in a single process with shared graceful shutdown.
package main

import (
	"os"

	gobale "github.com/PHX-Go/GoBale"
)

func main() {
	gobale.LoadEnv()

	support := gobale.New(os.Getenv("SUPPORT_TOKEN")).
		Name("support").
		AutoCommands().
		MustGo()

	sales := gobale.New(os.Getenv("SALES_TOKEN")).
		Name("sales").
		AutoCommands().
		MustGo()

	support.On().Cmd("start").Desc("پشتیبانی").Do(func(c *gobale.Ctx) {
		_, _ = c.Say("سلام! پیام خود را برای تیم پشتیبانی بفرستید.")
	})
	support.On().Msg().Do(func(c *gobale.Ctx) {
		_, _ = c.ReplyText("پیام شما ثبت شد ✅")
	})

	sales.On().Cmd("start").Desc("فروشگاه").Do(func(c *gobale.Ctx) {
		_, _ = c.Show("به بخش فروش خوش آمدید:", gobale.Row{"اشتراک ماهانه", "buy:1"})
	})
	sales.On().Callback("buy:{id}").Do(func(c *gobale.Ctx) {
		_, _ = c.Edit().Text("بستهٔ شماره " + c.Param("id") + " انتخاب شد.").Go()
	})

	// One SIGINT/SIGTERM drains and stops both bots cleanly.
	// For webhook delivery use:
	//   gobale.Fleet(support, sales).Webhook().URL("https://example.com/hooks").Addr(":8080").Go()
	if err := gobale.Fleet(support, sales).Polling().Timeout(30).Go(); err != nil {
		panic(err)
	}
}
