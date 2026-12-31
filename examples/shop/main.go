// Wallet payment flow: invoice, pre-checkout approval and receipt
package main

import (
	"os"

	gobale "github.com/PHX-Go/GoBale/v2"
)

func main() {
	gobale.LoadEnv() // reads .env from the working directory
	bot := gobale.New(os.Getenv("BOT_TOKEN")).MustGo()
	token := os.Getenv("WALLET_TOKEN")
	if token == "" {
		token = gobale.TestWalletToken
	}

	bot.On().Cmd("buy").Do(func(c *gobale.Ctx) {
		c.Pay().Invoice("اشتراک ماهانه", "دسترسی یک‌ماهه", "sub:30", token).
			Price("اشتراک", 50000).
			Go()
	})

	bot.On().PreCheckout().Do(func(c *gobale.Ctx) {
		c.PreCheckout().OK().Go()
	})

	bot.On().Payment().Do(func(c *gobale.Ctx) {
		p := c.Message.SuccessfulPayment
		c.Reply().Textf("پرداخت %s ریال موفق بود. پیگیری: %s", gobale.Money(p.TotalAmount), p.ProviderPaymentChargeID).Go()
		c.AskReview(30).Go()
	})

	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
