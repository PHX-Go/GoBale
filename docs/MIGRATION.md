# راهنمای مهاجرت از نسخهٔ قبلی

## از v2.1.0 به v2.2.0

| قبل | بعد |
|---|---|
| `import "github.com/PHX-Go/GoBale"` | `import "github.com/PHX-Go/GoBale/v2"` (و `go.mod`) |
| `.Photo("a.jpg")` | `.Photo(gobale.FilePath("a.jpg"))` |
| ارسال دوبارهٔ یک `FileReader` | برای هر ارسال `FileReader` تازه یا `FileBytes` بسازید |

## تغییرات API و رفتار

| در نسخهٔ قبلی | در نسخهٔ فعلی |
|---|---|
| `bot.Run().Polling().Go()` | همان؛ اکنون `error` برمی‌گرداند و با `SIGINT`/`SIGTERM` خاموشی امن انجام می‌دهد |
| هوک‌های `On().Stop()` | پیش از لغو `context` اجرا می‌شوند تا فراخوانی‌های API همچنان کار کنند |
| دستورهای ثبت‌نشده | دیگر `c.Cmd()`/`c.Args()` نمی‌گیرند و به ترتیب به `State`، `Unknown()`، `Text`، `Regex` و `Msg` می‌رسند |
| `c.SetState(s) (string, error)` | `c.SetState(s)` |
| `NormalizeSafirPhone` | `NormalizePhone` |
| متدهای `ChatChain` با خروجی `error` | برگردانندهٔ `*Call[T]`؛ با `.Go()` اجرا شوند (`bot.Leave` و `c.Leave` نیز افزوده شده‌اند) |
| `API(m).Param().Go()` | `bot.API(m).Param(k, v).Go()` |
| دکمهٔ `Style` / `Disabled` | متدهای زنجیره‌ای `.Primary()`، `.Success()`، `.Danger()` و `.Disabled()` |
| callback بی‌پاسخ | پس از پایان handler به‌صورت خودکار پاسخ داده می‌شود |
| ذخیرهٔ سشن | رابط `Store` دارای `ctx` به همراه پیاده‌سازی‌های `MemoryStore`، `FileStore`، `store/sqlstore` (PostgreSQL، SQLite، MySQL) و `store/redisstore` |

## قابلیت‌های جدید هسته

- **مسیریابی و کنترل جریان:** `DeepLink`، `Unknown`، `UnknownCallback`، `TopicCreated`، `Prefixes`، پرچم‌های `Flag` با `StrictFlags`، `Cooldown`، `Callback("buy:{id}")`، فیلترهای ترکیبی (`Filter`، `When`، `Unless`، `If`)، مدیریت خطا در handlerها (`DoE`، `E`، `UserErr`، `OnHandlerError`، `ErrorReply`) و دادهٔ تایپ‌دار `NewData[T]`.
- **ارسال و کانتکست:** `KeepAction` / `KeepTyping` / `WithAction` / `WithTyping`، `ForwardTo` / `CopyTo`، `CtxGet[T]`، `EditChain.Context`، استخراج UTF-16 در `MessageEntity` (`EntityText`، `Mentions`، `Commands`)، جداکنندهٔ مرکزی `{sep}` و میدل‌ورهای `CallbackDebounce`، `DistributedRateLimit` و `CollectMediaGroup`.
- **سرویس‌های بله:** `Profile()` (نام، توضیحات، تصویر و تنظیمات)، `Sticker()`، `Topics()`، `Commands()` / `AutoCommands()`، `AskReview()`، `WebhookInfo()` / `DeleteWebhook()`، `Business()`، `MiniApp()` (`Verify` همراه `ChatType`/`ChatInstance` و `Middleware`)، `Pay().Inquire` و `Safir` (همراه با `Upload` / `UploadContext` استریمی).
- **پایداری و مقیاس چندسروری:** `Recorder`/`Replay`، `Fleet` (چند بات)، `ChatRate` و `DistributedChatRate`، رابط‌های `Locker` و `OnceStore` روی `Store` (و `AtomicClient` در `redisstore`)، مهاجرت نسخه‌دار و دیالکت `MySQL` در `sqlstore`، `CircuitBreaker`، `Observer`/`ContextObserver` و نرمال‌سازی ارقام فارسی/عربی (`NormalizeDigits`).

## افزونه‌ها، مثال‌ها و ابزارها

- **تست و ابزار خط فرمان:** `gobaletest` (شبیه‌ساز آفلاین بات، کیبورد ریپلای و سفیر)، تست‌های یکپارچه‌سازی `//go:build integration` برای Redis و SQL، `cmd/gobale`، لینتر تایپ‌محور `cmd/gobalelint` (`go/types`) و `cmd/gobalesmoke` (تست دود زنده روی سرور بله).
- **پکیج‌های `x/*`:** `x/conv`، `x/flow`، `x/pager`، `x/menu`، `x/widgets` (شامل تقویم جلالی، کی‌پد، ستاره و `MultiSelect`)، `x/fa`، `x/users`، `x/acl`، `x/referral`، `x/support`، `x/signed`، `x/outbox`، `x/broadcast`، `x/schedule`، `x/orders` و `x/obs`.
- **مثال‌های جدید در `examples/`:** `examples/advanced`، `examples/fleet` و `examples/redis` (آداپتور `go-redis` برای Standalone، Sentinel و Cluster).

## قابلیت‌های حذف‌شده (خارج از API رسمی بله)

مواردی که خارج از API رسمی بله یا غیرضروری بودند حذف شده‌اند: `analytics`، `anticrash`، `dashboard`، `media_guard`، `warn_engine`، `socket`، `cpu_*`، `system`، `transfer`، `settings`، `event_bus`، پایگاه‌دادهٔ WAL (`bot.DB()`)، لاگر زنجیره‌ای (جایگزین با `log/slog`)، `Ngrok`، `DryRun`، `SendPoll`، `SetPhoto`، `Mute/Restrict` و `.Markdown()` (قالب متن در بله همیشه Markdown اختصاصی است).