# GoBale

کتابخانهٔ روان (Fluent / Dot-Style) برای ساخت بازو در **بله** با زبان Go و بدون هیچ وابستگی خارجی در هسته؛ منطبق با آخرین به‌روزرسانی API رسمی بله، سرویس سفیر، API کسب‌وکاری، پرداخت کیف‌پولی، مینی‌اپ و پیوندهای `ble.ir`.

```go
package main

import (
	"os"

	gobale "github.com/PHX-Go/GoBale/v2"
)

func main() {
	gobale.LoadEnv()
	bot := gobale.New(os.Getenv("BOT_TOKEN")).AutoCommands().MustGo()

	bot.On().Cmd("start").Desc("شروع کار").Do(func(c *gobale.Ctx) {
		c.Show("سلام "+c.From().FullName(), gobale.Row{"درباره", "about"}, gobale.Row{"خرید اشتراک", "buy:1"})
	})
	bot.On().Callback("buy:{id}").Do(func(c *gobale.Ctx) {
		c.Edit().Textf("محصول %d انتخاب شد", c.ParamInt("id")).Go()
	})

	if err := bot.Run().Polling().Go(); err != nil {
		panic(err)
	}
}
```

## نصب

```bash
go get github.com/PHX-Go/GoBale/v2
```

## امکانات اصلی

- **مسیریابی کامل:** `Cmd` (با alias، پیشوند دلخواه، پرچم‌های `Flag` و `/cmd@bot`)، `DeepLink`، `Unknown`، `Text`، `Regex`، `Callback` (`x`، `x:*`، `x:{id}` و دادهٔ تایپ‌دار `NewData[T]`)، `UnknownCallback`، `State`، `Photo/Video/Audio/Voice/Document/Animation/Sticker/Contact/Location`، `Join/Leave/TopicCreated/Payment/WebApp/PreCheckout`، `Msg` و `Edit`.
- **میدل‌ور، فیلتر و کنترل خطا:** `Use`، `Group`، `Guard`، `Filter`های ترکیبی (`When` / `Unless` / `If` / `And` / `Or` / `Not`)، `DoE` و `UserErr`، `Cooldown`، `RateLimit`، `DistributedRateLimit`، `CallbackDebounce`، `CollectMediaGroup` و `Logger`.
- **ارسال و ویرایش:** متن با تقسیم خودکار بالای ۴۰۹۶ کاراکتر، رسانه و استیکر (`.tgs` و ثابت)، آلبوم (`Album`)، موقعیت، مخاطب، `ForwardTo`/`CopyTo`، حذف خودکار (`Temp`)، مدیریت خودکار فایل (`file_id` / URL / `FilePath` / بایت) و تمدید خودکار وضعیت فعالیت (`KeepTyping` / `WithTyping`).
- **دکمه‌ها و جداکننده:** `Buttons`، `Grid`، `Confirm`، رنگ‌های `Primary/Success/Danger`، `Disabled`، `Copy`، `WebApp`، کیبورد ریپلای (`ReplyMenu` / `RemoveMenu`) و جداکنندهٔ مرکزی `{sep}`.
- **مدیریت چت و پروفایل:** `Chat()` (مسدودسازی، ارتقا/تنزل، سنجاق، لینک دعوت، خروج با `bot.Leave()` / `c.Leave()`)، `Topics()`، `Commands()`، `AskReview()` و `Profile()` (نام، توضیحات، تصویر و تنظیمات بات).
- **سشن، FSM و چندزبانگی:** `c.SetState`، `c.Session()` با ذخیره‌سازی خودکار و `I18n` (`NewI18n`، `c.T`، `c.SetLang`).
- **ذخیره‌سازی بدون وابستگی:** `MemoryStore`، `FileStore`، `store/sqlstore` (PostgreSQL، SQLite و MySQL همراه با مهاجرت نسخه‌دار) و `store/redisstore` (کلاینت داخلی RESP2 و پشتیبانی از `Locker` / `OnceStore` توزیع‌شده به همراه مثال آداپتور `go-redis` برای Cluster/Sentinel) — جزئیات در [docs/STORAGE.md](docs/STORAGE.md).
- **سرویس‌های بله:** پرداخت کیف‌پولی (`Pay`، `PreCheckout`، `Inquire`)، سرویس `Safir` (OTP عددی، قالب، پیام رمزدار، آپلود استریمی تا ۵۰۰MB)، `Business()`، `MiniApp()` (`Verify` همراه `ChatType`/`ChatInstance` و `Middleware`)، `Link()` (`ble.ir`) و استخراج UTF-16 در `MessageEntity`.
- **پایداری و مقیاس چندسروری:** اجرای هم‌زمان چت‌ها با حفظ ترتیب در هر چت، خاموشی امن، حذف تکرار آپدیت، `ChatRate` و `DistributedChatRate`، `Locker` و `OnceStore` توزیع‌شده، `CircuitBreaker`، `Observer` / `ContextObserver`، ضبط و بازپخش (`Recorder`/`Replay`) و اجرای چند بات (`Fleet`).

- **کیف پول و استیکرست:** بازگشت وجه، موجودی، تاریخچه، تسویه (`bot.Wallet`) و ساخت استیکرست (`bot.Stickers`).

## افزونه‌ها و ابزارها (`x/*`، `gobaletest`، `cmd/*`)

تمام افزونه‌ها صرفاً با کتابخانهٔ استاندارد Go نوشته شده‌اند:

- **گفت‌وگو و رابط کاربری:** `x/conv` (مکالمهٔ پویا با `AskText`/`AskPhoto`...)، `x/flow` (ویزارد خطی)، `x/pager` (لیست صفحه‌بندی‌شده)، `x/menu` (منو با پشتهٔ بازگشت)، `x/widgets` (تقویم جلالی، کی‌پد عددی، امتیاز ستاره‌ای، انتخاب چندتایی `MultiSelect`، نوار پیشرفت) و `x/fa` (تاریخ جلالی، حروف اعداد، زمان نسبی، پول).
- **عملیات، پشتیبانی و زیرساخت:** `x/users` (ثبت و آمار کاربران)، `x/acl` (نقش‌ها و دسترسی)، `x/referral` (دعوت و زیرمجموعه‌گیری با `DeepLink`)، `x/support` (سیستم تیکتینگ چنداپراتوره با پذیرش، ارجاع و پاسخ ریپلایی)، `x/signed` (امضای امن `callback_data` با پشتیبانی از `OnceStore` توزیع‌شده)، `x/outbox` (صف ارسال نرخ‌محدود)، `x/broadcast` (ارسال همگانی با قابلیت ادامه پس از قطع)، `x/schedule` (زمان‌بند ماندگار)، `x/orders` (چرخهٔ کامل سفارش با قفل توزیع‌شده و مغایرت‌گیری پرداخت) و `x/obs` (متریک Prometheus، `/healthz`، `/readyz` و گزارش خطا به مالک).
- **تست و ابزار خط فرمان:** `gobaletest` (شبیه‌ساز آفلاین بات، کیبورد ریپلای و سفیر)، `cmd/gobale` (ساخت پروژه با الگوهای آماده)، `cmd/gobalelint` (لینتر تایپ‌محور با `go/types` برای تشخیص زنجیره‌های ناتمام) و `cmd/gobalesmoke` (تست دود زنده روی سرور بله و سفیر).

## ابزارهای CLI

```bash
# ساخت پروژهٔ جدید
go run github.com/PHX-Go/GoBale/v2/cmd/gobale new mybot -template shop

# بررسی تایپ‌محور زنجیره‌های بدون .Go() یا .Do()
go run github.com/PHX-Go/GoBale/v2/cmd/gobalelint ./...

# تست دود زنده با بات واقعی
BOT_TOKEN=... SMOKE_CHAT_ID=... go run github.com/PHX-Go/GoBale/v2/cmd/gobalesmoke
```

## مستندات تکمیلی

- راهنمای جامع و کامل از صفر تا صد: [docs/GUIDE.md](docs/GUIDE.md)
- راهنمای ذخیره‌سازی، پایگاه‌داده، Redis و چندزبانگی: [docs/STORAGE.md](docs/STORAGE.md)
- راهنمای مهاجرت و تغییرات API: [docs/MIGRATION.md](docs/MIGRATION.md)

## بررسی و اجرای تست‌ها

```bash
go vet ./... && go test -race ./...
# تست یکپارچه‌سازی واقعی Redis و SQL:
go test -tags=integration -v ./store/redisstore/... ./store/sqlstore/...
```

## مجوز

منتشرشده تحت مجوز [MIT](LICENSE).