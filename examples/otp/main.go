// Safir: send a one-time password to a phone number without any bot update loop
package main

import (
	"fmt"
	"os"

	gobale "github.com/PHX-Go/GoBale/v2"
)

func main() {
	gobale.LoadEnv()
	safir := gobale.NewSafir(os.Getenv("SAFIR_KEY"), 123456789)
	code, _ := gobale.OTP(6)
	res, err := safir.To("0912 345 6789").OTP(code).Go()
	switch {
	case gobale.IsSafirCode(err, gobale.SafirNotBaleUser):
		fmt.Println("کاربر بله ندارد")
	case err != nil:
		fmt.Println("خطا:", err)
	default:
		fmt.Println("ارسال شد:", res.MessageID)
	}
}
