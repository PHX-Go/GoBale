// Command gobalesmoke runs live smoke checks against the Bale Bot API (and optionally Safir).
//
//	BOT_TOKEN=... SMOKE_CHAT_ID=... go run github.com/PHX-Go/GoBale/cmd/gobalesmoke
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	gobale "github.com/PHX-Go/GoBale"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errw io.Writer) int {
	gobale.LoadEnv()

	fs := flag.NewFlagSet("gobalesmoke", flag.ContinueOnError)
	fs.SetOutput(errw)
	token := fs.String("token", os.Getenv("BOT_TOKEN"), "Bale bot token")
	chatStr := fs.String("chat", firstNonEmpty(os.Getenv("SMOKE_CHAT_ID"), os.Getenv("OWNER_ID")), "target chat id for send/edit/photo checks")
	baseURL := fs.String("base", "", "override Bale API base URL")
	safirKey := fs.String("safir-key", os.Getenv("SAFIR_KEY"), "optional Safir api-access-key")
	safirBot := fs.Int64("safir-bot", parseInt64(os.Getenv("SAFIR_BOT_ID")), "optional Safir sender bot id")
	phone := fs.String("phone", os.Getenv("SMOKE_PHONE"), "optional target phone for Safir smoke check")
	safirBase := fs.String("safir-base", "", "override Safir base URL")
	keep := fs.Bool("keep", false, "keep smoke test messages in the chat instead of deleting them")
	timeout := fs.Duration("timeout", 20*time.Second, "overall smoke check timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*token) == "" {
		fmt.Fprintln(errw, "gobalesmoke: BOT_TOKEN or -token is required")
		return 2
	}

	b := gobale.New(*token).Quiet().Retries(1)
	if *baseURL != "" {
		b.BaseURL(*baseURL)
	}
	bot, err := b.Go()
	if err != nil {
		fmt.Fprintln(errw, "gobalesmoke:", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	fails := 0
	check := func(name string, fn func() (string, error)) {
		msg, err := fn()
		if err != nil {
			fails++
			fmt.Fprintf(out, "[FAIL] %-20s %v\n", name, err)
			return
		}
		fmt.Fprintf(out, "[PASS] %-20s %s\n", name, msg)
	}
	skip := func(name, reason string) {
		fmt.Fprintf(out, "[SKIP] %-20s %s\n", name, reason)
	}

	check("getMe", func() (string, error) {
		u, err := bot.Init(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("@%s (id=%d, join_groups=%v, topics=%v)", u.Username, u.ID, u.CanJoinGroups, u.HasTopicsEnabled), nil
	})

	check("getWebhookInfo", func() (string, error) {
		info, err := bot.WebhookInfo().Context(ctx).Go()
		if err != nil {
			return "", err
		}
		if info.URL == "" {
			return "no webhook (polling mode)", nil
		}
		return "webhook configured", nil
	})

	check("profile.read", func() (string, error) {
		n, err := bot.Profile().GetName().Context(ctx).Go()
		if err != nil {
			return "", err
		}
		_, err = bot.Profile().GetDescription().Context(ctx).Go()
		if err != nil {
			return "", err
		}
		_, err = bot.Profile().GetShortDescription().Context(ctx).Go()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("name=%q", n.Name), nil
	})

	check("miniapp.verify", func() (string, error) {
		raw := buildSignedInitData(*token, gobale.WebAppUser{ID: 1, FirstName: "Smoke"})
		d, err := bot.MiniApp().Verify(raw).Go()
		if err != nil {
			return "", err
		}
		if d.User == nil || d.User.ID != 1 || d.ChatType != "private" {
			return "", fmt.Errorf("unexpected parsed InitData: %+v", d)
		}
		return "HMAC signature & ChatType verified", nil
	})

	chatID := parseInt64(*chatStr)
	if chatID == 0 {
		skip("send/edit/delete", "set -chat or SMOKE_CHAT_ID to test live messaging")
		skip("photo/action", "set -chat or SMOKE_CHAT_ID to test media upload")
	} else {
		check("send/edit/delete", func() (string, error) {
			m, err := bot.Send(chatID).Context(ctx).
				Text("🧪 GoBale smoke test\n{sep}\nبررسی ارسال و دکمه‌های رنگی").
				Buttons(
					gobale.Btn("اصلی").Data("smoke:p").Primary(),
					gobale.Btn("تأیید").Data("smoke:s").Success(),
					gobale.Btn("حذف").Data("smoke:d").Danger(),
				).
				Buttons(
					gobale.Btn("کپی").Copy("GOBALE"),
					gobale.Btn("غیرفعال").Disabled(),
				).
				Go()
			if err != nil {
				return "", err
			}
			if _, err := bot.Edit(chatID, m.MessageID).Context(ctx).
				Text("🧪 GoBale smoke test (edited)").
				ClearButtons().
				Go(); err != nil {
				return "", err
			}
			if !*keep {
				if _, err := bot.Delete(chatID, m.MessageID).Context(ctx).Go(); err != nil {
					return "", err
				}
			}
			return fmt.Sprintf("msg_id=%d", m.MessageID), nil
		})

		check("photo/action", func() (string, error) {
			if _, err := bot.ChatAction(chatID, gobale.ActionTyping).Context(ctx).Go(); err != nil {
				return "", err
			}
			pngBytes, err := samplePNG()
			if err != nil {
				return "", err
			}
			m, err := bot.Send(chatID).Context(ctx).
				Photo(gobale.FileBytes("smoke.png", pngBytes)).
				Caption("🧪 GoBale photo upload smoke test").
				Go()
			if err != nil {
				return "", err
			}
			if !*keep {
				if _, err := bot.Delete(chatID, m.MessageID).Context(ctx).Go(); err != nil {
					return "", err
				}
			}
			return fmt.Sprintf("msg_id=%d", m.MessageID), nil
		})
	}

	if *safirKey != "" && *safirBot != 0 && *phone != "" {
		check("safir.send", func() (string, error) {
			sf := gobale.NewSafir(*safirKey, *safirBot)
			if *safirBase != "" {
				sf.BaseURL(*safirBase)
			}
			res, err := sf.To(*phone).Context(ctx).Text("🧪 GoBale Safir smoke test").Go()
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("message_id=%s", res.MessageID), nil
		})
	} else {
		skip("safir.send", "set -safir-key, -safir-bot and -phone to test Safir")
	}

	if fails > 0 {
		fmt.Fprintf(errw, "\ngobalesmoke: %d check(s) failed\n", fails)
		return 1
	}
	fmt.Fprintln(out, "\ngobalesmoke: all executed checks passed")
	return 0
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

func samplePNG() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.Set(x, y, color.RGBA{R: 0, G: 184, B: 148, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildSignedInitData(token string, u gobale.WebAppUser) string {
	ub, _ := json.Marshal(u)
	vals := url.Values{
		"auth_date":     {strconv.FormatInt(time.Now().Unix(), 10)},
		"query_id":      {"smoke-q"},
		"chat_type":     {"private"},
		"chat_instance": {"1"},
		"user":          {string(ub)},
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + vals.Get(k)
	}
	sec := hmac.New(sha256.New, []byte("WebAppData"))
	sec.Write([]byte(token))
	mac := hmac.New(sha256.New, sec.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return vals.Encode()
}