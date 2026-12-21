// Sessions, distributed locks and rate limits in Redis (Standalone, Sentinel or Cluster) via go-redis.
// This example needs: go get github.com/redis/go-redis/v9 (the library itself has no such dependency).
//
//go:build ignore

package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale"
	"github.com/PHX-Go/GoBale/store/redisstore"
	"github.com/PHX-Go/GoBale/x/orders"
	"github.com/PHX-Go/GoBale/x/signed"
	"github.com/redis/go-redis/v9"
)

// goRedisAdapter adapts redis.UniversalClient (Standalone, Sentinel and Cluster)
// to redisstore.Client, redisstore.Scanner and redisstore.AtomicClient.
type goRedisAdapter struct {
	rdb redis.UniversalClient
}

var delIfMatchScript = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("del", KEYS[1])
end
return 0
`)

func (a *goRedisAdapter) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := a.rdb.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (a *goRedisAdapter) Set(ctx context.Context, key, val string, ttl time.Duration) error {
	return a.rdb.Set(ctx, key, val, ttl).Err()
}

func (a *goRedisAdapter) Del(ctx context.Context, key string) error {
	return a.rdb.Del(ctx, key).Err()
}

func (a *goRedisAdapter) SetNX(ctx context.Context, key, val string, ttl time.Duration) (bool, error) {
	return a.rdb.SetNX(ctx, key, val, ttl).Result()
}

func (a *goRedisAdapter) DelIfMatch(ctx context.Context, key, val string) error {
	return delIfMatchScript.Run(ctx, a.rdb, []string{key}, val).Err()
}

func (a *goRedisAdapter) Scan(ctx context.Context, pattern string) ([]string, error) {
	scanNode := func(ctx context.Context, c *redis.Client) ([]string, error) {
		var keys []string
		it := c.Scan(ctx, 0, pattern, 500).Iterator()
		for it.Next(ctx) {
			keys = append(keys, it.Val())
		}
		return keys, it.Err()
	}

	if cc, ok := a.rdb.(*redis.ClusterClient); ok {
		var mu sync.Mutex
		var all []string
		err := cc.ForEachMaster(ctx, func(ctx context.Context, node *redis.Client) error {
			ks, err := scanNode(ctx, node)
			if err != nil {
				return err
			}
			mu.Lock()
			all = append(all, ks...)
			mu.Unlock()
			return nil
		})
		return all, err
	}

	var keys []string
	it := a.rdb.Scan(ctx, 0, pattern, 500).Iterator()
	for it.Next(ctx) {
		keys = append(keys, it.Val())
	}
	return keys, it.Err()
}

func main() {
	gobale.LoadEnv()

	addrs := strings.Split(os.Getenv("REDIS_ADDRS"), ",")
	if len(addrs) == 1 && addrs[0] == "" {
		addrs = []string{"127.0.0.1:6379"}
	}

	rdb := redis.NewUniversalClient(&redis.UniversalOptions{
		Addrs:      addrs,
		MasterName: os.Getenv("REDIS_SENTINEL_MASTER"), // set for Sentinel
		Password:   os.Getenv("REDIS_PASSWORD"),
	})
	defer rdb.Close()

	st := redisstore.New(&goRedisAdapter{rdb: rdb}, 24*time.Hour).Prefix("mybot:sess:")

	bot := gobale.New(os.Getenv("BOT_TOKEN")).
		Store(st).
		DistributedChatRate(1, 3).
		MustGo()

	// CallbackDebounce, DistributedRateLimit, signed.Once and orders.Orders
	// automatically use st as gobale.OnceStore / gobale.Locker across instances.
	bot.On().Use(
		gobale.DistributedRateLimit(500*time.Millisecond),
		gobale.CallbackDebounce(2*time.Second, "در حال پردازش..."),
	)

	sig := signed.New(os.Getenv("SIGN_SECRET")).Once().Store(st)
	sig.On(bot, "confirm", func(c *gobale.Ctx, args []string) {
		_ = c.Toast("تأیید یک‌بارمصرف انجام شد: " + args[0])
	})

	_ = orders.New(bot, orders.Config{
		ProviderToken: gobale.TestWalletToken,
		OnPaid: func(o *orders.Order, c *gobale.Ctx) {
			_, _ = bot.Send(o.Chat).Text("پرداخت موفق بود.").Go()
		},
	}).Mount()

	bot.On().Cmd("start").Do(func(c *gobale.Ctx) {
		_, _ = c.Reply().Text("سلام!").Buttons(
			gobale.Btn("تأیید امن").Data(sig.MustSign(c.UserID(), "confirm", 1)).Success(),
		).Go()
	})

	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
