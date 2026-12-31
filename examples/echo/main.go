// Echo bot: commands, buttons, state machine and media in a few lines
package main

import (
	"os"

	gobale "github.com/PHX-Go/GoBale/v2"
)

func main() {
	gobale.LoadEnv() // reads .env from the working directory
	bot := gobale.New(os.Getenv("BOT_TOKEN")).AutoCommands().MustGo()

	bot.On().Use(gobale.Logger())

	bot.On().Cmd("start").Desc("شروع کار با بازو").Do(func(c *gobale.Ctx) {
		c.Reply().Text("سلام "+c.From().FullName()).
			Buttons("درباره", "about", gobale.Btn("وب‌سایت").URL("https://bale.ai")).
			Go()
	})

	bot.On().Callback("about").Do(func(c *gobale.Ctx) {
		c.Edit().Text("ساخته شده با GoBale").Buttons("بازگشت", "home").Go()
	})

	bot.On().Cmd("name").Desc("ثبت نام").Do(func(c *gobale.Ctx) {
		c.SetState("ask_name")
		c.Reply().Text("نام شما چیست؟").Go()
	})
	bot.On().State("ask_name").Do(func(c *gobale.Ctx) {
		c.ClearState()
		c.Reply().Text("سلام " + c.Text()).Go()
	})

	bot.On().Msg().Do(func(c *gobale.Ctx) { c.Reply().Text(c.Text()).Go() })

	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
