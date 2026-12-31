// Sessions in PostgreSQL via pgx and translated messages.
// This example needs: go get github.com/jackc/pgx/v5 (the library itself has no such dependency).
//
//go:build ignore

package main

import (
	"context"
	"embed"
	"os"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/store/sqlstore"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed lang/*.json
var langFS embed.FS

func main() {
	gobale.LoadEnv()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	st := sqlstore.New(stdlib.OpenDBFromPool(pool))
	if err := st.Migrate(ctx); err != nil {
		panic(err)
	}

	tr := gobale.NewI18n("fa")
	if err := tr.LoadFS(langFS, "lang"); err != nil {
		panic(err)
	}

	bot := gobale.New(os.Getenv("BOT_TOKEN")).Store(st).I18n(tr).MustGo()
	bot.On().Cmd("start").Do(func(c *gobale.Ctx) {
		c.Reply().T("welcome", "name", c.From().FirstName).
			Buttons("English", "lang:en", "فارسی", "lang:fa").Go()
	})
	bot.On().Callback("lang:{code}").Do(func(c *gobale.Ctx) {
		c.SetLang(c.Param("code"))
		c.Show(c.T("lang_changed"))
	})
	bot.Run().Polling().Go()
}
