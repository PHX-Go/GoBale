// Mini app backend: opens the app from a button and verifies initData on the API
package main

import (
	"encoding/json"
	"net/http"
	"os"

	gobale "github.com/PHX-Go/GoBale/v2"
)

func main() {
	gobale.LoadEnv() // reads .env from the working directory
	bot := gobale.New(os.Getenv("BOT_TOKEN")).MustGo()
	appURL := os.Getenv("APP_URL") // https only

	bot.On().Cmd("start").Do(func(c *gobale.Ctx) {
		c.Reply().Text("برنامه را باز کنید").Buttons(gobale.Btn("باز کردن").WebApp(appURL).Primary()).Go()
	})
	bot.On().WebApp().Do(func(c *gobale.Ctx) { c.Reply().Text("دریافت شد: " + c.WebAppData()).Go() })

	mux := http.NewServeMux()
	mux.Handle("/api/me", bot.MiniApp().Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(gobale.MiniAppData(r.Context()).User)
	})))
	go http.ListenAndServe(":8081", mux)

	bot.Run().Polling().Go()
}
