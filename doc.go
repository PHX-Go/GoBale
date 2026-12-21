// Package gobale is a fluent, dot-style Go library for Bale bots (tapi.bale.ai), Safir and mini apps.
//
//	bot := gobale.New(token).AutoCommands().MustGo()
//	bot.On().Cmd("start").Desc("شروع").Do(func(c *gobale.Ctx) {
//		c.Reply().Text("سلام!").Buttons("درباره", "about").Go()
//	})
//	bot.Run().Polling().Go()
package gobale
