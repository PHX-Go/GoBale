# ذخیره‌سازی، هماهنگی توزیع‌شده و چندزبانگی

هستهٔ GoBale و بک‌اندهای ذخیره‌سازی آن هیچ وابستگی خارجی ندارند (`go.mod` بدون `require`)؛ درایور پایگاه‌داده یا کلاینت سفارشی در زمان استفاده توسط برنامهٔ شما اضافه می‌شود.

---

## رابط‌های `Store` و قابلیت‌های اختیاری

تمام ذخیره‌سازها رابط سه‌متدی `gobale.Store` را پیاده‌سازی می‌کنند:

```go
type Store interface {
	Load(ctx context.Context, key gobale.SessionKey) (*gobale.SessionData, error) // nil, nil یعنی رکورد وجود ندارد
	Save(ctx context.Context, key gobale.SessionKey, d *gobale.SessionData) error
	Delete(ctx context.Context, key gobale.SessionKey) error
}
```

### رابط‌های اختیاری روی `Store`

| رابط | متدها | کاربرد |
|---|---|---|
| `gobale.Lister` | `List(ctx, chat) ([]int64, error)` | پیمایش رکوردهای یک فضای نام (`x/users`، `x/broadcast`، `x/schedule`، `x/orders`، `x/referral`، `x/support`) |
| `gobale.Locker` | `Acquire(ctx, key, ttl) (unlock func(), ok bool, err error)` | قفل متقابل توزیع‌شده بین چند نمونهٔ بات (پشتیبانی خودکار در `x/orders`) |
| `gobale.OnceStore` | `SetOnce(ctx, key, ttl) (created bool, err error)` | ثبت اتمیک کلید یک‌بارمصرف یا بازهٔ نرخ در کل کلاستر (`x/signed`، `CallbackDebounce`، `DistributedRateLimit`، `DistributedChatRate`) |

اتصال هر `Store` به بات:

```go
bot := gobale.New(token).Store(st).MustGo()
```

### مقایسهٔ بک‌اندهای آماده

| پیاده‌سازی | پکیج | `Lister` | `Locker` / `OnceStore` | کاربرد |
|---|---|---|---|---|
| `NewMemoryStore(ttl)` | هسته | بله | خیر | پیش‌فرض بات (TTL پیش‌فرض ۲۴ ساعت)، سریع و داخل حافظه |
| `NewFileStore(path, ttl)` | هسته | بله | خیر | بات‌های تک‌نمونه‌ای با ذخیرهٔ اتمیک روی فایل JSON |
| `sqlstore.New(db, opts...)` | `store/sqlstore` | بله | خیر | محیط تولید با PostgreSQL، SQLite یا MySQL روی `database/sql` |
| `redisstore.New(client, ttl)` | `store/redisstore` | بله (`Scanner`) | بله (`AtomicClient`) | محیط تولید توزیع‌شده و پرسرعت با Redis |

### فضاهای نام رزروشده (`Namespace`)

افزونه‌های داخلی و داده‌های سفارشی با `gobale.Namespace(n)` در بخش شناسه‌های منفی (`gobale.IsReserved(chat)`) ذخیره می‌شوند. تمامی پیاده‌سازی‌های استاندارد (`MemoryStore`، `FileStore`، `sqlstore` و `redisstore`) رکوردهای این فضاهای نام را **از انقضای TTL و Cleanup معاف** می‌کنند تا اطلاعات کاربران، تیکت‌ها، دعوت‌ها، سفارش‌ها و زمان‌بندی‌ها از بین نروند.

---

## `MemoryStore` و `FileStore`

```go
// حافظه با انقضای ۲۴ ساعت (ttl <= 0 انقضا را غیرفعال می‌کند)
mem := gobale.NewMemoryStore(24 * time.Hour)
defer mem.Close()

// فایل JSON: هر ۵ ثانیه و هنگام خاموشی بات به‌صورت اتمیک ذخیره می‌شود
fs, err := gobale.NewFileStore("data/sessions.json", 7*24*time.Hour)
if err != nil {
	panic(err)
}
bot := gobale.New(token).Store(fs).MustGo()
```

---

## `sqlstore` (PostgreSQL، SQLite و MySQL)

`sqlstore` از مهاجرت نسخه‌دار پشتیبانی می‌کند: جدول `<table_name>_migrations` را می‌سازد و در نسخهٔ ۱ جدول سشن‌ها و در نسخهٔ ۲ ایندکس `updated_at` را به‌صورت ایمن و بدون تکرار اعمال می‌کند.

### PostgreSQL با `pgx`

```go
package main

import (
	"context"
	"os"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/store/sqlstore"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

func main() {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	defer pool.Close()

	db := stdlib.OpenDBFromPool(pool)
	st := sqlstore.New(db) // دیالکت پیش‌فرض: sqlstore.Postgres، جدول: gobale_sessions
	if err := st.Migrate(ctx); err != nil {
		panic(err)
	}
	st.StartCleanup(ctx, time.Hour, 30*24*time.Hour)

	bot := gobale.New(os.Getenv("BOT_TOKEN")).Store(st).MustGo()
	_ = bot.Run().Polling().Go()
}
```

### استفاده با MySQL و SQLite

```go
// MySQL (مثلاً با درایور github.com/go-sql-driver/mysql)
stMySQL := sqlstore.New(db, sqlstore.WithDialect(sqlstore.MySQL))
_ = stMySQL.Migrate(ctx)

// SQLite
stSQLite := sqlstore.New(db, sqlstore.WithDialect(sqlstore.SQLite))
_ = stSQLite.Migrate(ctx)
```

### گزینه‌ها و متدهای `sqlstore`

| گزینه / متد | توضیح | پیش‌فرض |
|---|---|---|
| `sqlstore.Table(name)` | نام جدول (معتبرسازی شده در برابر تزریق SQL، حداکثر ۴۹ کاراکتر) | `gobale_sessions` |
| `sqlstore.WithDialect(d)` | `Postgres` (`$1`، `JSONB`، `ON CONFLICT`)، `SQLite` (`?`، `TEXT`، `ON CONFLICT`) یا `MySQL` (`?`، `LONGTEXT`، `ON DUPLICATE KEY UPDATE`) | `Postgres` |
| `sqlstore.TTL(d)` | پنهان‌سازی سشن‌های غیرفعال قدیمی‌تر از `d` در زمان `Load` | غیرفعال (`0`) |
| `sqlstore.Timeout(d)` | مهلت زمانی هر کوئری | `5s` |
| `Migrate(ctx)` / `SchemaVersion(ctx)` | اجرای مهاجرت‌های در انتظار و خواندن شماره نسخهٔ فعلی اسکیما | — |
| `Cleanup(ctx, olderThan)` / `StartCleanup(...)` | حذف فیزیکی سشن‌های قدیمی (به جز فضاهای نام رزروشده) | — |

### تست یکپارچه‌سازی SQL

```bash
SQL_DRIVER=pgx SQL_DSN="postgres://user:pass@127.0.0.1:5432/db" SQL_DIALECT=postgres \
  go test -tags=integration -v ./store/sqlstore/...
```

---

## `redisstore`

### استفاده با کلاینت داخلی RESP2

کلاینت داخلی از `AUTH` (کاربر/رمز)، `SELECT` (شماره دیتابیس)، `TLS`، اتصال مجدد خودکار پس از قطع شبکه، `SCAN` (برای `Lister`)، `SET NX PX` و Lua `EVAL` (برای `Locker` و `OnceStore`) پشتیبانی می‌کند:

```go
conn := redisstore.Dial("127.0.0.1:6379", redisstore.Options{
	Password:    os.Getenv("REDIS_PASS"),
	DB:          0,
	DialTimeout: 5 * time.Second,
	IOTimeout:   5 * time.Second,
})
defer conn.Close()

st := redisstore.New(conn, 24*time.Hour).Prefix("mybot:sess:")
bot := gobale.New(token).Store(st).DistributedChatRate(1, 3).MustGo()
```

### استفاده با `go-redis` (Standalone، Sentinel و Redis Cluster)

برای استفاده از کلاستر یا سنتینل می‌توانید از کلاینت `go-redis/v9` (`redis.UniversalClient`) استفاده کنید؛ نمونهٔ کامل آداپتور دارای `Client`، `Scanner` و `AtomicClient` (`SetNX` + `DelIfMatch`) در فایل `examples/redis/main.go` قرار دارد.

رابط‌های مورد استفادهٔ `redisstore`:

```go
type Client interface {
	Get(ctx context.Context, key string) (val string, ok bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

type AtomicClient interface {
	SetNX(ctx context.Context, key, val string, ttl time.Duration) (created bool, err error)
	DelIfMatch(ctx context.Context, key, val string) error
}
```

### تست یکپارچه‌سازی Redis

```bash
REDIS_ADDR=127.0.0.1:6379 go test -tags=integration -v ./store/redisstore/...
```

---

## ساخت `Store` سفارشی

برای اتصال به پایگاه‌داده‌های دیگر، پیاده‌سازی سه متد `Store` (و در صورت نیاز `Lister`، `Locker` و `OnceStore`) کافی است. برای حفظ سازگاری با افزونه‌ها، در پیاده‌سازی TTL باید کلیدهایی که `gobale.IsReserved(key.Chat)` برای آن‌ها `true` است را منقضی نکنید.

---

## چندزبانگی (`I18n`)

```go
//go:embed lang/*.json
var langFS embed.FS

tr := gobale.NewI18n("fa")
if err := tr.LoadFS(langFS, "lang"); err != nil {
	panic(err)
}
// یا بارگذاری دستی:
tr.Add("en", map[string]string{"welcome": "Hello {name}!"})
_ = tr.LoadJSON("ar", jsonReader)

bot := gobale.New(token).I18n(tr).MustGo()
```

نمونهٔ فایل `lang/fa.json` (پشتیبانی از کلیدهای تو در تو با نقطه):

```json
{
  "welcome": "سلام {name}!\n{sep}\nخوش آمدید.",
  "menu": {
    "back": "◀ بازگشت"
  }
}
```

استفاده در handlerها:

```go
bot.On().Cmd("start").Do(func(c *gobale.Ctx) {
	c.Reply().T("welcome", "name", c.From().FirstName).
		Buttons(c.T("menu.back"), "home").
		Go()
})

bot.On().Callback("lang:{code}").Do(func(c *gobale.Ctx) {
	c.SetLang(c.Param("code"))
	c.Show(c.T("welcome", "name", c.From().FirstName))
})
```

- ترتیب تشخیص زبان کاربر: انتخاب ذخیره‌شده در سشن (`c.SetLang`) ← کد زبان بله (`User.LanguageCode` در صورت بارگذاری در کاتالوگ) ← زبان پیش‌فرض.
- کدهایی مانند `en-US` به `en` نرمال می‌شوند.
- اگر کلیدی در زبان کاربر نباشد، از زبان پیش‌فرض و در نهایت خود کلید برگردانده می‌شود.
- متدهای بررسی کاتالوگ: `tr.Has(lang)`، `tr.Langs()`، `tr.Default()` و `tr.T(lang, key, kv...)`.