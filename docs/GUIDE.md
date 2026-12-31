# راهنمای جامع GoBale

GoBale کتابخانهٔ Go برای ساخت بازو در **بله** است با سبک **dot / fluent**: هر عملیات یک زنجیره است و با `.Go()` (اجرا) یا `.Do()` / `.DoE()` (ثبت handler) تمام می‌شود. هستهٔ کتابخانه، بک‌اندهای ذخیره‌سازی و تمامی افزونه‌های آن بدون هیچ وابستگی خارجی و صرفاً با کتابخانهٔ استاندارد Go نوشته شده‌اند.

> منطبق با **GoBale v2.1.0**، آخرین مستندات رسمی API بله، سرویس سفیر، API کسب‌وکاری، پرداخت کیف‌پولی و مینی‌اپ.

---

## فهرست

1. [نصب، تنظیم `.env` و شروع سریع](#1-نصب-تنظیم-env-و-شروع-سریع)
2. [ساخت بات (`Builder` و متدهای `*Bot`)](#2-ساخت-بات-builder-و-متدهای-bot)
3. [اجرا: Polling، Webhook، ناوگان چندباتی (`Fleet`) و خاموشی امن](#3-اجرا-polling-webhook-ناوگان-چندباتی-fleet-و-خاموشی-امن)
4. [مسیریابی (`On`)، پرچم‌ها، پیشوندها و هشدار مسیر تکراری](#4-مسیریابی-on-پرچمها-پیشوندها-و-هشدار-مسیر-تکراری)
5. [فیلترهای ترکیبی (`Filter`)](#5-فیلترهای-ترکیبی-filter)
6. [مدیریت خطا در Handlerها](#6-مدیریت-خطا-در-handlerها)
7. [`Ctx`؛ اطلاعات و ابزار هر آپدیت](#7-ctx-اطلاعات-و-ابزار-هر-آپدیت)
8. [ارسال پیام، آلبوم و نشانگر فعالیت](#8-ارسال-پیام-آلبوم-و-نشانگر-فعالیت)
9. [دکمه‌ها، کیبوردها و دادهٔ تایپ‌دار](#9-دکمهها-کیبوردها-و-دادهٔ-تایپدار)
10. [ویرایش، حذف و پاسخ به دکمه](#10-ویرایش-حذف-و-پاسخ-به-دکمه)
11. [میانبرهای رابط](#11-میانبرهای-رابط)
12. [میدل‌ورها](#12-میدلورها)
13. [سشن، ماشین حالت، ذخیره‌سازی و هماهنگی توزیع‌شده](#13-سشن-ماشین-حالت-ذخیرهسازی-و-هماهنگی-توزیعشده)
14. [چندزبانگی و جداکنندهٔ مرکزی](#14-چندزبانگی-و-جداکنندهٔ-مرکزی)
15. [مدیریت گروه و کانال](#15-مدیریت-گروه-و-کانال)
16. [فایل‌ها](#16-فایلها)
17. [پروفایل، تنظیمات، دستورها، نظرسنجی و تاپیک](#17-پروفایل-تنظیمات-دستورها-نظرسنجی-و-تاپیک)
18. [پرداخت کیف‌پولی](#18-پرداخت-کیفپولی)
19. [سفیر (`Safir`)](#19-سفیر-safir)
20. [API کسب‌وکاری (`Business`)](#20-api-کسبوکاری-business)
21. [مینی‌اپ (`MiniApp`)](#21-مینیاپ-miniapp)
22. [پیوندهای `ble.ir` و قالب‌بندی متن](#22-پیوندهای-bleir-و-قالببندی-متن)
23. [لاگ، ضبط و بازپخش، `Observer` و مدارشکن](#23-لاگ-ضبط-و-بازپخش-observer-و-مدارشکن)
24. [خطاها، توابع کمکی و درگاه `API`](#24-خطاها-توابع-کمکی-و-درگاه-api)
25. [تست و ابزارهای CLI](#25-تست-و-ابزارهای-cli)
26. [افزونه‌های استاندارد (`x/*`)](#26-افزونههای-استاندارد-x)
27. [الگوهای آماده برای محیط تولید](#27-الگوهای-آماده-برای-محیط-تولید)
28. [خطاهای رایج و رفع سریع](#28-خطاهای-رایج-و-رفع-سریع)
29. [محدودیت‌های رسمی بله و ساختار پروژه](#29-محدودیتهای-رسمی-بله-و-ساختار-پروژه)

---

## 1. نصب، تنظیم `.env` و شروع سریع

```bash
go get github.com/PHX-Go/GoBale/v2
```

### پیش‌نیازها

- Go نسخهٔ `1.26` یا جدیدتر (در `go.mod` مقدار `go 1.26` تنظیم شده است).
- یک بازوی فعال ساخته‌شده از **@botfather** در بله و توکن با قالب `<digits>:<token>`.

### تنظیم `.env`

Go به شکل خودکار فایل `.env` را نمی‌خواند؛ با فراخوانی `gobale.LoadEnv()` پیش از ساخت بات، مقادیر داخل متغیرهای محیطی بارگذاری می‌شوند (متغیرهای محیطی سیستم همیشه بر `.env` اولویت دارند، فایل‌های مفقود بی‌صدا نادیده گرفته می‌شوند، `#` کامنت را آغاز می‌کند و کوتیشن‌ها حذف می‌شوند):

```env
BOT_TOKEN=123456789:AAxxxxxxxxxxxxxxxxxxxxxxxx
OWNER_ID=987654321
WALLET_TOKEN=
```

```go
gobale.LoadEnv()                  // خواندن .env در مسیر کاری فعلی
gobale.LoadEnv("config/.env")     // یا مسیر مشخص / چند مسیر
```

### اولین بات

```go
package main

import (
 "os"

 gobale "github.com/PHX-Go/GoBale/v2"
)

func main() {
 gobale.LoadEnv()
 bot := gobale.New(os.Getenv("BOT_TOKEN")).AutoCommands().MustGo()

 home := func(c *gobale.Ctx) {
  c.Show("سلام "+c.From().FullName()+"\n{sep}\nخوش آمدید!",
   gobale.Row{"درباره ما", "about"},
   gobale.Row{gobale.Btn("وب‌سایت").URL("https://bale.ai").Primary()},
  )
 }

 bot.On().Cmd("start").Desc("شروع کار").Do(home)
 bot.On().Callback("home").Do(home)
 bot.On().Callback("about").Do(func(c *gobale.Ctx) {
  c.Show("ساخته‌شده با GoBale", "بازگشت", "home")
 })

 if err := bot.Run().Polling().Go(); err != nil {
  panic(err)
 }
}
```

> **نکتهٔ مهم:** هر زنجیره در GoBale تا زمانی که با `.Go()` یا `.Do()` / `.DoE()` بسته نشود اجرا نمی‌شود. برای شناسایی خودکار زنجیره‌های ناتمام از ابزار تایپ‌محور `cmd/gobalelint` استفاده کنید.

---

## 2. ساخت بات (`Builder` و متدهای `*Bot`)

نقطهٔ شروع ساخت بات `gobale.New(token)` است و در پایان با `.Go()` (`(*Bot, error)`) یا `.MustGo()` ساخته می‌شود. قالب توکن بررسی می‌شود و در صورت خالی یا نادرست بودن، `ErrInvalidToken` **بدون چاپ خود توکن** برمی‌گردد.

### گزینه‌های `Builder`

| متد | توضیح | پیش‌فرض |
| --- | --- | --- |
| `Workers(n)` | سقف آپدیت‌های هم‌زمان در پردازشگر | `32` |
| `Queue(n)` | ظرفیت صف آپدیت‌ها پیش از فشار معکوس | `4096` |
| `BaseURL(u)` | تغییر آدرس پایهٔ API (پروکسی معکوس یا تست) | `https://tapi.bale.ai` |
| `Proxy(url)` | عبور ترافیک از پروکسی HTTP | ندارد |
| `HTTPClient(c)` | کلاینت HTTP سفارشی | ساخته‌شده با pool بهینه |
| `Timeout(d)` | مهلت زمانی هر درخواست HTTP | `30s` |
| `Retries(n)` | تعداد تلاش مجدد در خطای 429 و خطاهای گذرای امن | `3` |
| `RateLimit(perSecond)` | سقف سراسری درخواست در ثانیه (`0` = خاموش) | خاموش |
| `ChatRate(perSecond, burst)` | سقف ارسال به ازای هر چت (درون‌پردازه‌ای) | خاموش |
| `DistributedChatRate(perSecond, burst)` | سقف ارسال هر چت در چند سرور با `OnceStore` (همراه jitter و هشدار fallback) | خاموش |
| `Logger(*slog.Logger)` | لاگر `slog` سفارشی (بر سایر گزینه‌های لاگ اولویت دارد) | `slog.Default()` |
| `LogLevel(lvl)` | ساخت لاگر پیش‌فرض `stderr` با سطح مشخص و پوشش توکن | `Info` |
| `LogJSON()` | خروجی لاگ پیش‌فرض به صورت JSON | متنی |
| `Quiet()` | غیرفعال‌سازی کامل لاگ کتابخانه | خاموش |
| `SlowHandler(d)` | ثبت هشدار برای handlerهای کندتر از `d` (`0` = خاموش) | `5s` |
| `Name(name)` | برچسب `bot=<name>` در تمام لاگ‌ها | ندارد |
| `Store(s)` | ذخیره‌ساز سشن و افزونه‌ها | `MemoryStore(24h)` |
| `Owner(ids...)` / `Admin(id)` | ثبت شناسهٔ مالکان بات (مقادیر `<= 0` نادیده گرفته می‌شوند) | ندارد |
| `AutoCommands()` | انتشار خودکار دستورهای دارای `.Desc()` هنگام راه‌اندازی | خاموش |
| `Prefixes(p...)` | پیشوندهای مجاز دستور (مثل `"/"`, `"."`) | `"/"` |
| `NormalizeDigits()` | تبدیل خودکار ارقام فارسی/عربی به انگلیسی در `c.Text()` و آرگومان‌ها | خاموش |
| `Safir(apiKey, botID)` | پیکربندی سرویس سفیر روی بات | ندارد |
| `I18n(catalog)` | اتصال کاتالوگ چندزبانگی | ندارد |
| `Separator(unit, count)` | تنظیم جداکنندهٔ مرکزی `{sep}` با تکرار واحد (۱ تا ۱۰۰) | ۱۲×`➖` |
| `SeparatorText(full)` | تنظیم جداکنندهٔ مرکزی به‌صورت رشتهٔ دلخواه | ندارد |
| `SeparatorAuto(on)` | فعال یا غیرفعال کردن جایگزینی خودکار `{sep}` در پیام‌های خروجی | روشن |
| `OnError(fn)` | هوک دریافت `panic` و خطاهای غیرکاربری handler | ندارد |
| `OnHandlerError(fn)` | جایگزینی کامل رفتار مدیریت خطا در `E`/`DoE` | پیش‌فرض |
| `ErrorReply(text)` | پیام عمومی ارسالی به کاربر هنگام خطای داخلی در `E`/`DoE` | ندارد |
| `Observer(o)` | اتصال ناظر متریک (`Observer` یا `ContextObserver`) | ندارد |
| `CircuitBreaker(n, cooldown)` | قطع موقت تماس با API پس از `n` خطای پیاپی سرور/شبکه | خاموش |
| `Recorder(r)` | ضبط آپدیت‌های ورودی برای بازپخش و عیب‌یابی | ندارد |
| `ShutdownTimeout(d)` | حداکثر انتظار برای پایان کارهای در جریان هنگام خاموشی | `15s` |
| `HandlerTimeout(d)` | لغو `c.Context()` هر آپدیت پس از `d` (`0` = نامحدود) | نامحدود |
| `KeepTempOnStop()` | نگه داشتن پیام‌های `Temp()` هنگام خاموشی به‌جای حذف فوری | خاموش |

> **نکته دربارهٔ `DistributedChatRate`:** برای جلوگیری از بیدار شدن هم‌زمان همهٔ درخواست‌ها روی یک چت پرمصرف (thundering herd)، به بازهٔ انتظار مقدار تصادفی (jitter) اضافه می‌شود و اگر `OnceStore` خطای موقت بدهد، یک هشدار `Warn` ثبت شده و به محدودکنندهٔ محلی بازگشت داده می‌شود.

### متدهای کلیدی روی `*Bot`

`Logger()`، `Token()`، `IsOwner(id)`، `Username()`، `Name()`، `Init(ctx)`، `Me()`، `Sep()`، `Store()`، `Stats()`، `Process(u)`، `Push(u)`، `Go(fn)`، `WebhookPath()`، `Handler()`، `WebhookInfo()`، `DeleteWebhook()`، `Updates()`، `Run()`، `On()`، `Send(chat)`، `Edit(chat, msgID)`، `Delete(chat, msgID)`، `Chat(chat)`، `Leave(chat)`، `IsAdmin(ctx, chat, user)`، `File(fileID)`، `Pay(chat)`، `Topics(chat)`، `Commands()`، `AskReview(userID, delay)`، `Profile()`، `Business()`، `MiniApp()`، `Link()`، `Safir()`، `I18n()`، `API(method)`، `Replay(r)` و `ReplayFile(path)`.

---

## 3. اجرا: Polling، Webhook، ناوگان چندباتی (`Fleet`) و خاموشی امن

### Polling

```go
err := bot.Run().
 Context(ctx).     // اختیاری: لغو دستی؛ SIGINT و SIGTERM همیشه پشتیبانی می‌شوند
 Polling().
 Timeout(30).      // ثانیهٔ long polling (پیش‌فرض 30)
 Limit(100).       // سقف هر دسته (1 تا 100)
 DropPending().    // نادیده گرفتن آپدیت‌های انباشته‌شده با offset=-1
 Go()
```

- به‌صورت پیش‌فرض آپدیت پس از ورود به صف تأیید می‌شود. با `.AckAfterHandle()` تأیید پس از پایان handlerها انجام می‌شود تا با کرش چیزی گم نشود (handlerها باید idempotent باشند؛ آلبوم‌های بافرشده در `CollectMediaGroup` پوشش داده نمی‌شوند).
- پیش از شروع حلقه، `deleteWebhook` فراخوانی می‌شود تا تداخلی با وب‌هوک قبلی نباشد.
- خطای شبکه با backoff نمایی تا ۳۰ ثانیه تکرار می‌شود؛ خطای `401`/`404` متوقف شده و خطا برمی‌گرداند.
- برای دریافت دستی آپدیت‌ها می‌توان از `bot.Updates().Offset(o).Limit(n).Timeout(s).Go()` استفاده کرد.

### Webhook

پورت‌های پشتیبانی‌شده در بله برای وب‌هوک **443** و **88** هستند.

```go
err := bot.Run().Webhook().
 URL("https://bot.example.com"). // آدرس عمومی HTTPS
 Addr(":8443").                  // آدرس شنود داخلی (پیش‌فرض :8080 یا :443 با Cert)
 Path("/custom-hook").           // اختیاری؛ پیش‌فرض مسیر مخفی مشتق از توکن (bot.WebhookPath())
 Cert("cert.pem", "key.pem").    // اختیاری؛ TLS مستقیم داخل برنامه
 Go()
```

برای نصب روی سرور HTTP موجود خودتان (`net/http`، `chi`، `gin` و غیره):

```go
mux.Handle(bot.WebhookPath(), bot.Handler())
```

وضعیت و حذف وب‌هوک:

```go
info, err := bot.WebhookInfo().Go()
ok, err := bot.DeleteWebhook().Go()
```

### اجرای چند بات هم‌زمان (`Fleet`)

```go
support := gobale.New(tokenA).Name("support").MustGo()
sales := gobale.New(tokenB).Name("sales").MustGo()

// حالت Polling
err := gobale.Fleet(support, sales).
 Context(ctx).
 Polling().
 Timeout(30).
 FailFast(). // اختیاری: توقف کل ناوگان با اولین خطای کشنده
 Go()

// یا حالت Webhook با یک سرور مشترک
err = gobale.Fleet(support, sales).
 Webhook().
 URL("https://example.com/hooks").
 Addr(":8080").
 Go()
```

دو بات با توکن یکسان در یک ناوگان رد می‌شوند تا روی آپدیت‌های هم تداخل ایجاد نکنند.

### هوک‌های شروع/توقف و ترتیب خاموشی امن

```go
bot.On().Start().Do(func(b *gobale.Bot) { b.Logger().Info("آماده") })
bot.On().Stop().Do(func(b *gobale.Bot)  { b.Send(ownerID).Text("بات متوقف شد").Go() })
```

ترتیب خاموشی با دریافت `SIGINT` / `SIGTERM` یا لغو `Context`:

1. توقف دریافت آپدیت جدید (در وب‌هوک ابتدا سرور HTTP بسته می‌شود و درخواست‌های جدید پاسخ `503` می‌گیرند تا بله دوباره ارسال کند).
2. اتمام handlerهای در جریان و کارهای `bot.Go()` / `c.Go()` تا مهلت `ShutdownTimeout`.
3. تأیید نهایی `offset` در Polling (فقط در صورت اتمام کامل کارها تا آپدیتی گم نشود).
4. اجرای هوک‌های `On().Stop()` در حالی که API بله هنوز فعال است.
5. حذف فوری پیام‌های `Temp()` و `Del().Delay()` در صف انتظار (مگر `KeepTempOnStop()` فعال باشد).
6. لغو `workCtx` و بستن اتصال‌های HTTP و `Store`.

- فشار دادن **Ctrl+C دوم** فرآیند انتظار را فوراً قطع می‌کند.

### ترتیب پردازش آپدیت‌ها

آپدیت‌های **یک چت همیشه به ترتیب** در mailbox اختصاصی همان چت (`executor`) پردازش می‌شوند، در حالی که چت‌های مختلف **موازی** اجرا می‌شوند. آپدیت با `update_id` تکراری (مثل ارسال مجدد وب‌هوک) در حافظهٔ ۲۰۴۸ تای اخیر شناسایی و حذف می‌شود.

---

## 4. مسیریابی (`On`)، پرچم‌ها، پیشوندها و هشدار مسیر تکراری

نقطهٔ ورود ثبت تمام مسیرها `bot.On()` است. هر مسیر با `.Do(handlers...)` یا `.DoE(handlers...)` بسته می‌شود.

### جدول مسیرها

| مسیر | کاربرد |
| --- | --- |
| `Cmd("start", "menu")` | دستورها (با چند نام مستعار، حساس به حروف نیست، پشتیبانی از `/cmd@botname`) |
| `DeepLink(patterns...)` | پارامتر `/start <param>`؛ بدون الگو هر پارامتر غیرخالی را می‌گیرد (`"ref42"`، `"ref_*"`، `"ord:{id}"`) |
| `Unknown()` | متن شبیه دستور (پیشوند معتبر و شروع‌شده با حرف) که ثبت نشده و کاربر در حالت FSM نیست |
| `Text("منو", "🏠 خانه")` | تطبیق دقیق متن پیام (ایده‌آل برای دکمه‌های ریپلای) |
| `Regex(pattern)` | تطبیق با عبارت منظم؛ گروه‌ها با `c.ParamAt(i)` و گروه‌های نام‌دار با `c.Param("name")` |
| `Callback(pattern)` | کلیک دکمهٔ inline: دقیق (`"home"`)، پیشوندی (`"page:*"`) یا پارامتری (`"buy:{id}"`) |
| `UnknownCallback()` | دکمه‌های inline که با هیچ مسیر `Callback` تطبیق نخوردند |
| `State(name)` | پیام‌های دریافتی هنگام حضور کاربر در وضعیت مشخص FSM |
| `Photo()` `Video()` `Audio()` `Voice()` `Document()` `Animation()` `Sticker()` `Contact()` `Location()` | نوع محتوای پیام |
| `Kind(k)` | مسیر کلی با ثابت‌های `gobale.Kind*` |
| `Join()` `Leave()` `TopicCreated()` | پیام‌های سرویس ورود عضو، خروج عضو و ایجاد تاپیک جدید |
| `Payment()` | رسید پرداخت موفق (`SuccessfulPayment`) |
| `WebApp()` | دادهٔ ارسالی مینی‌اپ از طریق `sendData` |
| `PreCheckout()` | بررسی پیش از نهایی شدن پرداخت کیف‌پولی (پاسخ حداکثر ظرف ۱۰ ثانیه) |
| `Msg()` | هر پیامی که توسط مسیرهای اختصاصی قبلی گرفته نشده باشد |
| `Edit()` | پیام‌های ویرایش‌شده (`edited_message`) |

### ترتیب تطبیق پیام ورودی

1. پیام‌های سرویس (`Join`، `Leave`، `TopicCreated`، `Payment`، `WebApp`)
2. `DeepLink` (اگر `/start <param>` باشد و با الگوی ثبت‌شده بخواند)
3. دستورهای **ثبت‌شده** (`Cmd`)
4. وضعیت فعال FSM (`State`) — بنابراین دستورات ثبت‌نشده مثل `/cancel` داخل ویزارد یا مکالمه به وضعیت فعال می‌رسند
5. `Unknown()` (اگر کاربر در وضعیت FSM نباشد و نام با حرف شروع شود)
6. `Text` دقیق (هم با متن خام و هم با ارقام نرمال‌شده تطبیق داده می‌شود)
7. `Regex` به ترتیب ثبت
8. نوع محتوا (`Photo` و ...)
9. `Msg()`

### هشدار ثبت تکراری مسیرها

کتابخانه ثبت دوبارهٔ هر مسیر را با لاگ `WARN` اطلاع می‌دهد:

- **مسیرهای دقیق (مبتنی بر map):** `Cmd`، `Text`، `Callback` دقیق، `State`، `Kind`، `Msg`، `Edit`، `PreCheckout`، `Unknown` و `UnknownCallback` — **ثبت بعدی جایگزین قبلی می‌شود** (`the later one wins`).
- **مسیرهای ترتیبی (مبتنی بر slice):** `DeepLink`، `Regex` و `Callback` پارامتری (`*` یا `{id}`) — **ثبت قبلی اولویت دارد** (`the earlier one wins`).

### گزینه‌های مسیر و گروه‌بندی

```go
bot.On().Use(gobale.Logger()) // میدل‌ور سراسری

admin := bot.On().Group(gobale.AdminsOnly("فقط ادمین دسترسی دارد"))
admin.Cmd("ban").
 Desc("مسدود کردن کاربر").
 Groups().
 Cooldown(5*time.Second, "لطفاً %s صبر کنید").
 Do(banHandler)
```

- `Desc(text)`: ثبت توضیح دستور برای انتشار با `AutoCommands()` یا `Commands().FromRoutes()`.
- `Guard(fn)`: لغو بی‌صدای مسیر در صورت بازگشت `false`.
- `Private()` / `Groups()` / `Admins()` / `Owner()`: محدودیت‌های آمادهٔ مسیر.
- `Cooldown(d, alert)`: محدودیت فاصلهٔ زمانی به ازای هر کاربر (`%s` با زمان باقی‌مانده جایگزین می‌شود).
- `Prefix(p...)`: محدود کردن دستور به پیشوندهای خاص.

### پیشوندهای دلخواه و پرچم‌ها (`Flag`)

```go
bot := gobale.New(token).Prefixes("/", ".").MustGo()

bot.On().Cmd("ban").
 Flag("d", "days").Int().Default(1).Help("مدت محرومیت به روز").
 Flag("r", "reason").Str().Help("دلیل").
 Flag("s", "silent").Bool().
 StrictFlags(). // اختیاری: رد کردن پرچم‌های ناشناخته با خطای راهنما
 OnFlagError(func(c *gobale.Ctx, e *gobale.FlagError) {
  c.Reply().Text("خطا در ورودی: " + e.Reason).Go()
 }).
 Do(func(c *gobale.Ctx) {
  days := c.FlagInt("days") // یا c.FlagInt("d")
  reason := c.FlagString("reason", "ندارد")
  silent := c.FlagBool("silent")
  hasDays := c.Has("days") // true فقط اگر کاربر مقدار داده باشد
  args := c.Args()         // فقط آرگومان‌های غیراز پرچم (با پشتیبانی کوتیشن "..." / '...' / «...»)
  _, _, _, _ = days, reason, silent, hasDays
  _ = args
 })
```

قواعد مهم پرچم‌ها:

- فقط پرچم‌های اعلام‌شده پارس می‌شوند و بقیهٔ توکن‌های `-x` به‌عنوان آرگومان عادی باقی می‌مانند (مگر `.StrictFlags()` فعال باشد).
- اعداد منفی مثل `-5` هرگز پرچم تلقی نمی‌شوند.
- پس از `--` تمام توکن‌ها آرگومان عادی‌اند.
- `.Required()` پرچم را اجباری می‌کند و در صورت نبود یا خطای نوع (مثل متن به‌جای عدد)، پاسخ راهنما و `Help` به‌صورت خودکار فرستاده می‌شود.

---

## 5. فیلترهای ترکیبی (`Filter`)

```go
// حذف عکس ارسالی توسط کاربران غیرادمین در گروه
bot.On().Photo().
 When(gobale.Group().And(gobale.Admin().Not())).
 Do(func(c *gobale.Ctx) { _ = c.Delete() })

// دستور فقط برای مالک یا کاربران خاص و نه زبان انگلیسی
bot.On().Cmd("panel").
 When(gobale.Any(gobale.Owner(), gobale.From(1001, 1002))).
 Unless(gobale.Lang("en")).
 Do(panelHandler)

// اعمال میدل‌ور فقط روی گروه‌ها
bot.On().Use(gobale.If(gobale.Group(), antiSpam))
```

فیلترهای آماده:
`Private()`، `Group()`، `Channel()`، `Admin()`، `Owner()`، `Callback()`، `Edited()`، `IsReply()`، `Forwarded()`، `HasText()`، `OfKind(kinds...)`، `From(userIDs...)`، `InChat(chatIDs...)`، `Lang(codes...)`، `Contains(sub)`، `Matches(regex)`، `Func(fn)` و ترکیب‌گرهای `And`، `Or`، `Not`، `All`، `Any`.

---

## 6. مدیریت خطا در Handlerها

با `DoE` و `E` می‌توانید از handlerها `error` برگردانید:

```go
bot.On().Cmd("pay").DoE(func(c *gobale.Ctx) error {
 amount := c.ArgInt(0)
 if amount <= 0 {
  return gobale.UserErr("مبلغ باید مثبت باشد.") // به کاربر ریپلای (یا روی دکمه Alert) می‌شود
 }
 if err := processPayment(c.UserID(), amount); err != nil {
  return err // خطای غیرکاربری: لاگ Error + گزارش به OnError + پیام ErrorReply (اگر تنظیم شده باشد)
 }
 return nil
})

// استفاده درون Use / Group / Do معمولی:
bot.On().Use(gobale.E(authCheck))
```

- `gobale.UserErr(msg)` / `gobale.UserErrf(...)`: خطای قابل نمایش به کاربر است و لاگ Error نمی‌خورد.
- خطای `403` (مسدود شدن بات توسط کاربر) به‌صورت `Warn` ثبت می‌شود.
- برای سفارشی‌سازی کامل از `Builder.OnHandlerError(func(*Ctx, error))` و برای پاسخ عمومی در خطاهای سیستمی از `Builder.ErrorReply("خطایی رخ داد")` استفاده کنید.

---

## 7. `Ctx`؛ اطلاعات و ابزار هر آپدیت

| دسته | متدها |
| --- | --- |
| **هویت و پیام** | `ChatID()`، `UserID()`، `From()`، `Text()`، `IsPrivate()`، `IsGroup()`، `IsChannel()`، `IsEdited()`، `IsOwner()`، `IsAdmin()`، `Target()` (کاربر هدف از روی ریپلای یا اولین آرگومان عددی) |
| **دستور و پارامتر** | `Cmd()`، `Prefix()`، `IsUnknownCmd()`، `Args()`، `Arg(i, def...)`، `ArgInt(i, def...)`، `ArgsFrom(i)`، `Payload()`، `StartParam()`، `Has(flag)`، `FlagString`، `FlagInt`، `FlagBool` |
| **کالبک و Regex** | `CallbackData()`، `Param(name)`، `ParamAt(i)`، `ParamInt(name, def...)`، `ParamInt64(name, def...)` |
| **موجودیت‌های متن (UTF-16)** | `c.Message.ContentEntities()`، `c.Message.EntityText(e)`، `c.Message.EntitiesOf(t)`، `c.Message.Mentions()`، `c.Message.Commands()` |
| **کنترل جریان و زمینه** | `Next()`، `Abort()`، `Context()`، `Set(k, v)`، `Get(k)`، `gobale.CtxGet[T](c, k)`، `Go(fn)`، `Log()`، `Sep()` |
| **بازارسال و کپی سریع** | `ForwardTo(targetChat)`، `CopyTo(targetChat)` |
| **سشن، زبان و عملیات** | `Session()`، `State()`، `SetState(s)`، `ClearState()`، `T(...)`، `Lang()`، `SetLang(l)`، `VerifiedPhone()`، `WebAppData()` |

نمونه استخراج دقیق منشن‌ها با پشتیبانی از ایموجی و متن فارسی (UTF-16):

```go
bot.On().Msg().Do(func(c *gobale.Ctx) {
 mentions := c.Message.Mentions() // مثلا ["@ali", "@sara"]
 _ = mentions
})
```

---

## 8. ارسال پیام، آلبوم و نشانگر فعالیت

شروع زنجیره از `c.Send()`، `c.Reply()`، `bot.Send(chatID)` یا میان‌برهای `c.ReplyText(s)` و `c.SendText(s)`.

### انواع محتوا (هر پیام دقیقاً یک نوع؛ ترکیب دو نوع متفاوت `ErrConflictingContent` برمی‌گرداند)

- `Text(s)` / `Textf(fmt, a...)` / `T(key, kv...)` (تقسیم خودکار بالای ۴۰۹۶ کاراکتر روی خطوط یا کلمات؛ کیبورد زیر تکهٔ آخر قرار می‌گیرد)
- `Photo(f)`، `Video(f)`، `Audio(f)`، `Doc(f)`، `Voice(f)`، `Anim(f)`، `Sticker(f)` (استیکر ثابت یا `.tgs` بدون کپشن)
- `Location(lat, lon)` + `.Accuracy(m)` (شعاع ۰ تا ۱۵۰۰ متر)
- `Contact(phone, first, last)`
- `Forward(fromChat, msgID)` و `Copy(fromChat, msgID)`

### گزینه‌های ارسال

`Caption(s)`، `ReplyTo(id)`، `Thread(id)`، `Markup(m)`، `Buttons(...)`، `Grid(cols, ...)`، `Confirm(yes, no)`، `ReplyMenu(...)`، `ReplyGrid(cols, ...)`، `RemoveMenu()`، `Temp(d)`، `Business()`، `Context(ctx)`.

### آلبوم (`sendMediaGroup`)

```go
msgs, err := c.Send().Temp(5 * time.Minute).Album().
 Photo("FILE_ID_1", "تصویر اول").
 Photo(gobale.FilePath("pic2.jpg")).
 Video("FILE_ID_3").
 Go()
```

### نشانگر فعالیت (`sendChatAction`)

ثابت‌های آماده: `ActionTyping`، `ActionUploadPhoto`، `ActionRecordVideo`، `ActionUploadVideo`، `ActionRecordVoice`، `ActionUploadVoice`، `ActionChooseSticker`.

برای عملیات طولانی (بیش از ۶ ثانیه) از `KeepTyping` / `KeepAction` / `WithTyping` / `WithAction` استفاده کنید تا وضعیت به‌صورت خودکار هر ۴.۵ ثانیه تمدید شود:

```go
c.Typing() // ارسال یک‌بار

c.WithTyping(func() {
 // پردازش طولانی بدون قطع شدن نشانگر «در حال نوشتن...»
 res := slowGenerateReport()
 c.Reply().Text(res).Go()
})
```

---

## 9. دکمه‌ها، کیبوردها و دادهٔ تایپ‌دار

### دکمهٔ inline (`Btn`)

```go
c.Reply().Text("عملیات:").
 Buttons("ساده", "simple", gobale.Btn("تأیید").Data("ok").Success()).
 Buttons(
  gobale.Btn("لینک").URL("https://bale.ai").Primary(),
  gobale.Btn("کپی").Copy("CODE-123"),
  gobale.Btn("مینی‌اپ").WebApp("https://app.example.com"),
  gobale.Btn("تکمیل").Disabled(),
 ).
 Grid(2, "۱", "p:1", "۲", "p:2", "۳", "p:3").
 Go()
```

- هر دکمهٔ inline (غیر از `Disabled()`) باید دقیقاً یک اقدام (`Data`/`URL`/`WebApp`/`Copy`) و حداکثر ۶۴ بایت `callback_data` داشته باشد.
- سازندهٔ مستقل: `gobale.InlineMarkup().Row(...).Grid(...).Build()` و تابع کمکی `gobale.CB("buy", 42)` ← `"buy:42"`.
- در `c.Show` اگر یک `[]any` (مثل خروجی `stars.Row(0)`) دارید، مستقیم بنویسید `gobale.Row(stars.Row(0))` (در Go استفاده از `...` داخل تبدیل نوع مجاز نیست).

### کیبورد ریپلای (`ReplyMenu`)

```go
c.Send().Text("گزینه را انتخاب کنید:").
 ReplyMenu("🛒 فروشگاه", "📞 پشتیبانی").
 ReplyMenu(
  gobale.ReplyBtn("ارسال شماره").Contact().Style(gobale.StylePrimary),
  gobale.ReplyBtn("ارسال موقعیت").Location(),
 ).
 Go()

c.Send().Text("منو بسته شد.").RemoveMenu().Go()
```

### دادهٔ تایپ‌دار برای دکمه‌ها (`NewData[T]`)

```go
type Buy struct {
 ID   int
 Qty  uint8
 Gift bool
}

var buyData = gobale.NewData[Buy]("buy")

// ساخت دکمه
c.Reply().Text("انتخاب محصول:").Buttons(buyData.Btn("خرید ۲ عدد", Buy{ID: 42, Qty: 2, Gift: true})).Go()

// دریافت امن با تایپ مشخص
bot.On().Callback(buyData.Pattern()).Do(buyData.Handle(func(c *gobale.Ctx, v Buy) error {
 _, err := c.Reply().Textf("سفارش کالا %d به تعداد %d", v.ID, v.Qty).Go()
 return err
}))
```

---

## 10. ویرایش، حذف و پاسخ به دکمه

`EditChain` از متدهای `Text`، `Textf`، `T` (چندزبانگی)، `Caption`، `Captionf`، `Markup`، `Buttons`، `Grid`، `ClearButtons`، `Message` و `Context` پشتیبانی می‌کند:

```go
// ویرایش پیام دکمه یا پیام مشخص
c.Edit().Text("به‌روز شد").Buttons("بازگشت", "home").Go()
c.Edit().Textf("آیا افزودن %d عدد از کالای #%d را تأیید می‌کنید؟", qty, id).Confirm("ok", "cancel").Go()
c.Edit().T("welcome", "name", c.From().FirstName).Go()
c.Edit().Caption("زیرنویس جدید").Go()
c.Edit().Captionf("تصویر %d از %d", i, total).Go()
c.Edit().ClearButtons().Go()
bot.Edit(chatID, msgID).Context(ctx).Text("متن").Go()

// حذف پیام (مجاز برای پیام‌های کمتر از ۴۸ ساعت)
_ = c.Delete()
_ = c.Del().Delay(10 * time.Second).Go()
_, _ = bot.Delete(chatID, msgID).Go()

// پاسخ به callback (دکمه‌های بی‌پاسخ پس از handler خودکار پاسخ خالی می‌گیرند)
_ = c.Answer().Text("انجام شد").Go()
_ = c.Answer().Text("دسترسی ندارید").Alert().Go()
```

- وقتی `c.Edit().T(...)` صدا زده می‌شود زبان کاربر جاری اعمال می‌شود و روی `bot.Edit(...)` از زبان پیش‌فرض کاتالوگ استفاده می‌شود.
- کلاینت‌های قدیمی با شناسهٔ callback شروع‌شده با `1` به‌صورت خودکار متن پاسخ را در قالب پیام دریافت می‌کنند.
- خطای «message is not modified» در ویرایش خطا محسوب نمی‌شود.

---

## 11. میانبرهای رابط

```go
home := func(c *gobale.Ctx) {
 c.Show("منوی اصلی\n{sep}\nانتخاب کنید:",
  gobale.Row{"محصولات", "shop", "سبد خرید", "cart"},
  gobale.Row{"پشتیبانی", "support"},
 )
}
bot.On().Cmd("start").Do(home)
bot.On().Callback("home").Do(home)

c.Say("سلام!", "دکمه", "btn") // ارسال پیام جدید به چت فعلی
_ = c.Toast("ذخیره شد")        // اعلان کوتاه بالای صفحه روی دکمه
_ = c.Alert("موجودی کافی نیست") // هشدار مودال روی دکمه
```

`Show` روی دستور، پیام جدید می‌فرستد و روی دکمه همان پیام (متن یا کپشن) را ویرایش می‌کند.

---

## 12. میدل‌ورها

| میدل‌ور | توضیح |
| --- | --- |
| `gobale.Logger()` | ثبت لاگ برای هر آپدیت همراه با زمان پردازش |
| `gobale.RateLimit(perSec, burst, onLimit...)` | محدودیت نرخ سطل توکن به ازای هر کاربر (محلی) |
| `gobale.DistributedRateLimit(cooldown, onLimit...)` | محدودیت نرخ بین چند سرور با `OnceStore` (بازگشت خودکار به حافظه در صورت نبود) |
| `gobale.CallbackDebounce(window, alert...)` | جلوگیری از کلیک‌های تکراری سریع روی یک دکمهٔ inline (سازگار با `OnceStore`) |
| `gobale.CollectMediaGroup(wait, fn)` | تجمیع پیام‌های یک آلبوم ورودی دارای `MediaGroupID` و تحویل یکجا به `fn` **داخل mailbox همان چت** |
| `gobale.AdminsOnly(msg...)` | محدود به مدیران چت |
| `gobale.OwnerOnly(msg...)` | محدود به مالکان بات |
| `gobale.PrivateOnly()` / `gobale.GroupOnly()` | محدود به نوع چت |

> **ایمنی `Session` در `CollectMediaGroup`:** کالبک آلبوم از طریق `executor` همان چت اجرا می‌شود؛ بنابراین اگر کاربر بلافاصله پس از آلبوم پیام دیگری بفرستد، تغییرات `Session` در آلبوم پیش از پردازش پیام بعدی ذخیره (`flush`) می‌شوند و تداخلی رخ نمی‌دهد.

```go
bot.On().Use(
 gobale.DistributedRateLimit(500*time.Millisecond),
 gobale.CallbackDebounce(time.Second, "در حال پردازش..."),
 gobale.CollectMediaGroup(400*time.Millisecond, func(c *gobale.Ctx, msgs []*gobale.Message) {
  _, _ = c.Reply().Textf("آلبوم با %d فایل دریافت شد.", len(msgs)).Go()
 }),
)
```

---

## 13. سشن، ماشین حالت، ذخیره‌سازی و هماهنگی توزیع‌شده

هر `(chat_id, user_id)` یک سشن دارد که در صورت تغییر به‌صورت خودکار پس از handler ذخیره (یا با خالی شدن پاک) می‌شود.

```go
bot.On().Cmd("reg").Do(func(c *gobale.Ctx) {
 c.SetState("ask_name")
 c.Say("نام شما؟")
})
bot.On().State("ask_name").Do(func(c *gobale.Ctx) {
 c.Session().Set("name", c.Text())
 c.ClearState()
 c.Say("خوش آمدی " + c.Session().String("name"))
})
```

متدهای `Session`: `State()`، `SetState(s)`، `Set(k, v)`، `Get(k)`، `Has(k)`، `Del(k)`، `Clear()`، `String`، `Int`، `Int64`، `Float64`، `Bool` و `gobale.SessionGet[T](s, k)`.

### رابط‌های اختیاری روی `Store`

| رابط | متد | کاربرد |
| --- | --- | --- |
| `gobale.Lister` | `List(ctx, chat) ([]int64, error)` | پیمایش شناسه‌های یک فضای نام |
| `gobale.BatchLoader` | `LoadAll(ctx, chat) (map[int64]*SessionData, error)` | بارگذاری یکجای یک فضای نام و حذف الگوی N+1 (استفادهٔ خودکار در `x/users`) |
| `gobale.Locker` | `Acquire(ctx, key, ttl) (unlock func(), ok bool, err error)` | قفل توزیع‌شده (`x/orders`، `x/support`، `x/referral`، `x/schedule` و `x/broadcast`) |
| `gobale.OnceStore` | `SetOnce(ctx, key, ttl) (created bool, err error)` | ثبت اتمیک یک‌بارمصرف (`x/signed`، `x/schedule`، `CallbackDebounce`، `DistributedRateLimit` و `DistributedChatRate`) |

### مقایسهٔ ذخیره‌سازهای آماده

| پیاده‌سازی | مسیر | `Lister` | `BatchLoader` | `Locker` / `OnceStore` | توضیح |
| --- | --- | --- | --- | --- | --- |
| `NewMemoryStore(ttl)` | هسته | بله | بله | خیر | حافظه با TTL (پیش‌فرض ۲۴ ساعت) |
| `NewFileStore(path, ttl)` | هسته | بله | بله | خیر | ذخیرهٔ اتمیک در فایل JSON |
| `sqlstore.New(db, opts...)` | `store/sqlstore` | بله | بله (`SELECT` واحد) | خیر | PostgreSQL، SQLite و MySQL روی `database/sql` با مهاجرت نسخه‌دار و تراکنشی |
| `redisstore.New(conn, ttl)` | `store/redisstore` | بله (`Scanner`) | بله (`MGET` در دسته‌های ۵۰۰ تایی روی `MGetClient`) | بله (`AtomicClient`) | کلاینت داخلی RESP2 و سازگار با `go-redis` |

- فضاهای نام رزروشده با `gobale.Namespace(n)` (`IsReserved(chat)`) هیچ‌گاه در اثر TTL یا `Cleanup` پاک نمی‌شوند.
- در `sqlstore.Migrate()` هر گام مهاجرت (DDL + درج نسخه در جدول `_migrations`) روی PostgreSQL و SQLite داخل یک **تراکنش** اجرا می‌شود (روی MySQL به‌علت auto-commit بودن DDL مستقیم اجرا می‌شود).

جزئیات کامل و مثال آداپتور `go-redis` (Cluster / Sentinel) در [STORAGE.md](STORAGE.md) و `examples/redis/main.go` آمده است.

---

## 14. چندزبانگی و جداکنندهٔ مرکزی

### چندزبانگی (`I18n`)

```go
tr := gobale.NewI18n("fa")
_ = tr.LoadFS(langFS, "lang") // فایل‌های fa.json و en.json (پشتیبانی از کلیدهای تو در تو مثل "menu.back")
bot := gobale.New(token).I18n(tr).MustGo()

c.Reply().T("welcome", "name", c.From().FirstName).Go()
c.Edit().T("welcome", "name", c.From().FirstName).Go()
c.SetLang("en")
```

اولویت انتخاب زبان: انتخاب ذخیره‌شده در سشن ← `language_code` کاربر در بله ← زبان پیش‌فرض.

### جداکنندهٔ مرکزی (`Separator`)

پیش‌فرض ۱۲ بار کاراکتر `➖` است و عبارت `{sep}` در تمام متن‌ها، کپشن‌ها، ویرایش‌ها، آلبوم‌ها و ترجمه‌ها جایگزین می‌شود:

```go
bot := gobale.New(token).Separator("─", 16).MustGo()
// یا: .SeparatorText("•—•—•")
// یا غیرفعال‌سازی جایگزینی خودکار: .SeparatorAuto(false)

c.Reply().Text("گزارش\n{sep}\nتعداد: ۱۰").Go()
msg := gobale.Text().Line("عنوان").Sep().Line("متن").Go()
sep := c.Sep() // یا bot.Sep() یا gobale.Separator("─", 10)
```

---

## 15. مدیریت گروه و کانال

همهٔ عملیات مدیریتی روی `c.Chat()` یا `bot.Chat(chatID)` در دسترس‌اند (نیازمند ادمین بودن بات در چت هدف):

| متد | توضیح |
| --- | --- |
| `Ban(uid)` / `Unban(uid, onlyIfBanned...)` / `Kick(uid)` | مسدود، رفع مسدودی، اخراج بدون مسدودی دائم |
| `Leave()` / `bot.Leave(chat)` / `c.Leave()` | خروج بات از گروه یا کانال |
| `Info()` / `MembersCount()` / `Member(uid)` / `Admins()` | اطلاعات چت، تعداد اعضا و مدیران (`bot.IsAdmin` با کش ۳۰ ثانیه‌ای) |
| `Pin(msgID)` / `Unpin(msgID...)` / `UnpinAll()` | مدیریت سنجاق پیام‌ها |
| `Title(t)` / `Desc(d)` / `DelPhoto()` | تغییر عنوان، توضیحات و حذف تصویر چت |
| `NewInvite()` / `ExportInvite()` / `RevokeInvite(link)` | مدیریت لینک‌های دعوت |
| `Promote(uid)...Go()` / `Demote(uid)` | اعطا یا سلب حقوق مدیریتی (`ChangeInfo`، `PostMessages`، `EditMessages`، `DeleteMessages`، `ManageVideoChats`، `InviteUsers`، `RestrictMembers`، `All`) |

---

## 16. فایل‌ها

### ارسال فایل

همهٔ متدهای رسانه مقادیر زیر را می‌پذیرند:

- رشتهٔ `file_id` (پیشنهادی، بدون سقف نرخ آپلود)
- رشتهٔ URL (`http://` یا `https://`)
- `gobale.FileID(id)`، `gobale.FileURL(u)`، `gobale.FilePath(p)`، `gobale.FileBytes(name, b)`، `gobale.FileReader(name, r)`

> رشتهٔ معمولی **هرگز** فایل محلی را آپلود نمی‌کند؛ برای آپلود از دیسک فقط `gobale.FilePath(p)` را به کار ببرید.
> `FileReader` یک‌بارمصرف است: درخواست تکرار نمی‌شود (حتی با 429) و استفادهٔ دوباره `ErrReaderConsumed` برمی‌گرداند.

### استیکرست

```go
s := bot.Stickers(ownerID)
file, err := s.Upload(gobale.FilePath("cat.png")).Go()
ok, err := s.CreateSet("cats_by_mybot", "گربه‌ها",
 gobale.InputSticker{Sticker: file.FileID, Format: "static", EmojiList: []string{"🐱"}},
).Go()
ok, err = s.AddToSet("cats_by_mybot", gobale.InputSticker{Sticker: gobale.FilePath("dog.png"), Format: "static"}).Go()
```

> مستندات بله فیلدهای `InputSticker` را ذکر نکرده است؛ ساختار آن مطابق API تلگرام است.

### دریافت و دانلود فایل

```go
bot.On().Document().Do(func(c *gobale.Ctx) {
 savedPath, err := c.File(c.Message.Document.FileID).Save("downloads/")
 url, err := c.File(c.Message.Document.FileID).URL() // معتبر به مدت حدود ۱ ساعت
 _, _ = savedPath, url
})
```

---

## 17. پروفایل، تنظیمات، دستورها، نظرسنجی و تاپیک

### پروفایل و تنظیمات بات (`bot.Profile()`)

```go
p := bot.Profile()
p.Name("دستیار فروش").Go()                        // ۱ تا ۶۴ کاراکتر
p.Description("برای شروع /start بزنید").Go()       // تا ۵۱۲ کاراکتر ("" = حذف)
p.ShortDescription("فروشگاه آنلاین").Go()          // تا ۲۵۵ کاراکتر ("" = حذف)
p.Photo(gobale.FilePath("avatar.png")).Go()        // فقط آپلود جدید (file_id/URL مجاز نیست)
p.RemovePhoto().Go()
p.Settings().CanJoinGroups(true).Topics(true).UserTopics(false).Go()

name, _ := p.GetName().Go()
desc, _ := p.GetDescription().Go()
short, _ := p.GetShortDescription().Go()
```

### منوی دستورها و نظرسنجی

```go
bot.Commands().Add("start", "شروع").Add("help", "راهنما").Go()
bot.Commands().FromRoutes().Go()
cmds, _ := bot.Commands().Get()
_, _ = bot.Commands().Clear()

c.AskReview(30).Go() // نمایش فرم امتیازدهی پس از ۳۰ ثانیه
```

### تاپیک‌ها (مخصوص چت خصوصی با بات)

```go
topic, _ := c.Topics().Create("تیکت #۱۲").Go()
c.Send().Thread(topic.MessageThreadID).Text("پیام داخل تاپیک").Go()
c.Topics().Rename(topic.MessageThreadID, "تیکت #۱۲ (بسته)").Go()
c.Topics().Delete(topic.MessageThreadID).Go()
```

---

## 18. پرداخت کیف‌پولی

مبالغ به **ریال** است. توکن تست آزمایشی `gobale.TestWalletToken` فقط توسط حساب **مالک فعلی بازو** قابل پرداخت است. تأیید نهایی پرداخت باید **صرفاً** با دریافت آپدیت `SuccessfulPayment` (`On().Payment()`) انجام شود.

```go
bot.On().Cmd("buy").Do(func(c *gobale.Ctx) {
 c.Pay().Invoice("اشتراک", "دسترسی یک‌ماهه", "sub:30", walletToken).
  Price("اشتراک", 50000).
  Photo("https://example.com/item.png").
  Go()
})

// یا ساخت شناسه پرداخت برای مینی‌اپ (openInvoice):
// invoiceID, err := c.Pay().Invoice(...).Price(...).Link()

bot.On().PreCheckout().Do(func(c *gobale.Ctx) {
 q := c.Checkout()
 if q.TotalAmount != 50000 {
  c.PreCheckout().Reject("مبلغ نامعتبر است").Go()
  return
 }
 c.PreCheckout().OK().Go() // حداکثر ظرف ۱۰ ثانیه
})

bot.On().Payment().Do(func(c *gobale.Ctx) {
 p := c.Message.SuccessfulPayment
 c.Reply().Textf("پرداخت %s ریال موفق بود. پیگیری: %s", gobale.Money(p.TotalAmount), p.ProviderPaymentChargeID).Go()
})

// استعلام تراکنش:
tx, err := bot.Pay(0).Inquire(txID).Go()
```

### بازگشت وجه

```go
// amount=0 یعنی کل مبلغ؛ مبلغ جزئی حداقل ۱۰۰۰ ریال
r, err := bot.Pay(userID).Refund(userID, chargeID, 0).Go()
```

هر فراخوانی یک بازگشت وجه **جدید** است؛ اگر پاسخی نرسید، پیش از تکرار با `Inquire` وضعیت را بررسی کنید. متد سازگار با تلگرام: `RefundStar(userID, chargeID)`. در `x/orders` متد `Refund(ctx, orderID, amount)` وضعیت سفارش را هم ثبت می‌کند.

### کیف پول و تسویه

```go
w := bot.Wallet(walletToken)
balance, err := w.Balance().Go()
history, err := w.Transactions().Page(1).Size(50).Between(from, to).Go()

id := gobale.NewRequestID()           // پیش از ارسال ذخیره‌اش کنید
res, err := w.Settle(id).Go()         // موفقیت یعنی «ثبت شد»، نه واریز نهایی
status, err := w.InquireSettlement(id).Go() // پس از قطع پاسخ، با همان شناسه
_, err = w.DailyCashout(true).Go()
```

`Balance`، `Settle`، `InquireSettlement` و `DailyCashout` فقط برای کیف پول تجاری جدیدِ متعلق به خود بازو کار می‌کنند.

---

## 19. سفیر (`Safir`)

ارسال پیام به شماره موبایل بدون نیاز به گفتگوی قبلی کاربر با بات:

```go
safir := gobale.NewSafir(apiKey, botID) // یا bot.Safir()

code, _ := gobale.OTP(6)
res, err := safir.To("0912 345 6789").OTP(code).Go()

safir.To("09123456789").
 Text("کد پیگیری شما آماده است").
 CopyText("TRK-991").
 Link("مشاهده سفارش", "https://example.com/o/1").
 MiniApp("باز کردن برنامه", "https://app.example.com").
 CopyButton("کپی کد", "TRK-991").
 Go()

// پیام رمزدار و قالبی:
safir.To("09123456789").Secure().Template("tpl_id", map[string]string{"name": "علی"}).Go()

// آپلود استریمی فایل تا ۵۰۰MB:
fid, err := safir.UploadContext(ctx, gobale.FilePath("doc.pdf"))
safir.To("09123456789").Text("فایل شما").File(fid).Go()
```

- شمارهٔ موبایل به‌صورت خودکار نرمال‌سازی می‌شود (`989123456789`)؛ `request_id` یکتا تولید می‌شود (یا با `.RequestID(id)` تنظیم می‌شود).
- کدهای خطای سفیر: `SafirInternal` (2)، `SafirRateLimit` (3)، `SafirInvalidInput` (4)، `SafirInvalidPhone` (8)، `SafirNotBaleUser` (17)، `SafirNoCredit` (20)، `SafirContactsLimit` (21) با بررسی `gobale.IsSafirCode(err, code)`.

---

## 20. API کسب‌وکاری (`Business`)

مسیر `/business/bot<TOKEN>/...` با سهمیهٔ ارسال مجزا برای چت‌های خصوصی و فایل‌ها از طریق `file_id`:

```go
bot.Business().Send(userID).Text("یادآوری تمدید اشتراک").Go()
bot.Business().Send(userID).Photo("FILE_ID").Caption("تصویر").Go()
bot.Business().Send(userID).Forward(fromChatID, msgID).Go()
me, err := bot.Business().Me().Go()
```

فراخوانی روش‌های غیرپشتیبانی‌شده (کانال، آپلود multipart، URL، آلبوم یا استیکر) پیش از شبکه خطای `ErrBusinessUnsupported` برمی‌گرداند.

---

## 21. مینی‌اپ (`MiniApp`)

```go
// اعتبارسنجی initData در سرور
data, err := bot.MiniApp().Verify(rawInitData).MaxAge(24 * time.Hour).Go()
// فیلدها: data.User، data.QueryID، data.ChatType، data.ChatInstance، data.StartParam، data.AuthDate

// میدل‌ور آماده برای API وب (خواندن از X-Init-Data یا Authorization: bale <initData>)
mux.Handle("/api/profile", bot.MiniApp().Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
 info := gobale.MiniAppData(r.Context())
 _ = json.NewEncoder(w).Encode(info.User)
})))

// دریافت شماره تأییدشدهٔ کاربر از طریق مخاطب
bot.On().Contact().Do(func(c *gobale.Ctx) {
 if phone, ok := c.VerifiedPhone(); ok {
  c.Say("شمارهٔ تأییدشده: " + phone)
 }
})
```

---

## 22. پیوندهای `ble.ir` و قالب‌بندی متن

### پیوندهای `ble.ir`

```go
bot.Link().Chat()
bot.Link().Start("ref_42")
bot.Link().StartGroup()
bot.Link().App("order_1", "compact") // compact یا fullscreen
bot.Link().Direct("shop", "p1")

gobale.LinkUser("username")
gobale.LinkStart("bot", "param")
gobale.LinkStartGroup("bot")
gobale.LinkMiniApp("bot", "param", "fullscreen")
gobale.LinkDirectApp("bot", "short", "param")
gobale.LinkShare("https://example.com", "متن اشتراک‌گذاری")
gobale.LinkJoin("invite_token")
```

### قالب‌بندی متن

`Bold(s)` (` *s* `)، `Italic(s)` (` _s_ `)، `Link(title, url)`، `Code(s)`، `InlineCode(s)`، `Tooltip(title, body)`، `Mention(name, uid)`، `SendLink(label, val)`، `Hashtag(tag)`، `Todo(done, label)` و سازندهٔ قالب:

```go
txt := gobale.Text().
 Line("سلام ", "{name}").
 Sep().
 Line("موجودی: ", "{bal}").
 Bind("name", "علی").
 Bind("bal", gobale.Money(150000)).
 Go()
```

---

## 23. لاگ، ضبط و بازپخش، `Observer` و مدارشکن

- **لاگ در handler:** `c.Log().Info("رویداد", "key", val)` به‌صورت خودکار شامل `update`، `chat`، `user` و `cmd` است و در لاگر پیش‌فرض توکن بات را با `<token>` جایگزین می‌کند.
- **ضبط و بازپخش:**

  ```go
  rec, _ := gobale.NewFileRecorder("updates.jsonl")
  rec.Redact(func(u *gobale.Update) { /* پنهان‌سازی داده‌های حساس */ })
  bot := gobale.New(token).Recorder(rec).MustGo()
  // بازپخش در محیط تست یا اشکال‌زدایی:
  n, err := bot.ReplayFile("updates.jsonl")
  ```

- **ناظر (`Observer` / `ContextObserver`):** برای پیاده‌سازی متریک یا Tracing همراه با `context.Context` بدون وابستگی خارجی.
- **مدارشکن (`CircuitBreaker`):** پس از تعداد مشخصی خطای پیاپی سرور (`5xx`) یا شبکه، درخواست‌ها به مدت `cooldown` با `ErrCircuitOpen` متوقف می‌شوند.

---

## 24. خطاها، توابع کمکی و درگاه `API`

- بررسی خطاها: `gobale.IsAPIError(err)`، `gobale.IsRateLimited(err)`، `gobale.IsForbidden(err)` و خطاهای نگهبان `ErrNoChat`، `ErrEmptyMessage`، `ErrFileTooLarge`، `ErrCallbackDataTooLong`، `ErrBusinessUnsupported`، `ErrInvalidToken`، `ErrInvalidPhone`، `ErrBadInitData`، `ErrExpiredInitData`، `ErrConflictingContent`، `ErrConflictingKeyboards`، `ErrCaptionNeedsMedia`، `ErrCaptionTooLong`، `ErrInvalidButton`، `ErrInvalidLocation`، `ErrInvalidContact`، `ErrBadData`، `ErrCircuitOpen`.
- خطاهای افزونه‌ها: `support.ErrAlreadyClaimed`، `support.ErrTicketClosed`، `support.ErrLockTimeout`، `referral.ErrLockTimeout`، `broadcast.ErrRunning`، `conv.ErrTimeout`، `conv.ErrCancelled`، `signed.ErrSig` / `ErrExpired` / `ErrUsed`، `outbox.ErrFull` / `ErrStopped`.
- توابع کمکی: `ToEnDigits(s)`، `NormalizePhone(s)`، `Money(n)`، `FormatBytes(n)`، `OTP(len)`، `CB(parts...)`.
- درگاه فرار برای هر متد خام API:

  ```go
  raw, err := bot.API("getStickerSet").Param("name", "pack_name").Go()
  ```

---

## 25. تست و ابزارهای CLI

### تست آفلاین بات و سفیر (`gobaletest`)

```go
func TestBot(t *testing.T) {
 tt := gobaletest.New(t, func(b *gobale.Builder) { b.Owner(1) })
 register(tt.Bot)

 u := tt.User(7).Name("علی").Lang("fa")
 u.Says("/start").Presses("buy:1")
 tt.ExpectText(7, "سبد")
 _ = tt.Toasts()

 // تست کیبورد ریپلای:
 // u.TapsMenu("🛒 فروشگاه")

 // تست سفیر:
 sf := gobaletest.NewSafir(t)
 _, _ = sf.Safir.To("09123456789").OTP("1234").Go()
 if sf.Last().OTP != "1234" {
  t.Fatal("unexpected OTP")
 }
}
```

### تست یکپارچه‌سازی واقعی پایگاه‌داده و Redis (`//go:build integration`)

```bash
# Redis واقعی
REDIS_ADDR=127.0.0.1:6379 go test -tags=integration -v ./store/redisstore/...

# SQL واقعی (با درایور لینک‌شده در باینری تست)
SQL_DRIVER=pgx SQL_DSN="postgres://..." SQL_DIALECT=postgres go test -tags=integration -v ./store/sqlstore/...
```

### تست دود زنده روی سرور واقعی بله (`cmd/gobalesmoke`)

```bash
BOT_TOKEN=123456:TOKEN SMOKE_CHAT_ID=987654 go run github.com/PHX-Go/GoBale/v2/cmd/gobalesmoke
# برای تست هم‌زمان سفیر:
# ... -safir-key="..." -safir-bot=123 -phone="09123456789"
```

### تولید پروژه (`cmd/gobale`) و لینتر تایپ‌محور (`cmd/gobalelint`)

```bash
go run github.com/PHX-Go/GoBale/v2/cmd/gobale new mybot -template basic   # الگوها: basic, support, shop
go run github.com/PHX-Go/GoBale/v2/cmd/gobalelint ./...
```

`gobalelint` با تحلیل نوع `go/types` (از طریق `go list -export`) زنجیره‌های ناتمام را هم در عبارات مستقیم و هم در متغیرهای زنجیره‌ای (`s := c.Send().Text("x")` بدون `.Go()`) تشخیص می‌دهد و در صورت خطای کامپایل یا `go list`، پیام دقیق `stderr` را برمی‌گرداند.

---

## 26. افزونه‌های استاندارد (`x/*`)

> افزونه‌های دارای فهرست‌گیری (`users`، `broadcast`، `schedule`، `orders.Reconcile`، `referral.Top`، `support.List`) از `gobale.Lister` استفاده می‌کنند؛ `x/users` در صورت وجود `gobale.BatchLoader` بدون الگوی N+1 همه‌چیز را یکجا می‌خواند.

### انتخاب بین `x/conv` و `x/flow`

| ویژگی | `x/conv` | `x/flow` |
| --- | --- | --- |
| سبک نوشتن | دستوری و پویا (مثل کد عادی با `if`/`for`) | اعلانی و زنجیره‌ای (مناسب فرم‌های استاندارد) |
| نگهداری وضعیت | حافظه (goroutine) | روی `Store` (مقاوم در برابر ری‌استارت) |
| چندنمونه‌ای (Multi-instance) | نیازمند sticky session | کاملاً سازگار با `sqlstore`/`redisstore` |
| رسانه و دکمه | `AskText`، `AskInt`، `AskPhoto`، `AskDocument`، `AskLocation`، `AskContact`، `AskCallback` | `Text`، `Int`، `Choice`، `Confirm` + اعتبارسنجی، بازگشت، رد کردن و شرط `When` |

### `x/conv` — مکالمهٔ پویا و شرطی

```go
cm := conv.New().Mount(bot)
bot.On().Cmd("order").Do(func(c *gobale.Ctx) {
 cm.Start(c, func(s *conv.Session) {
  s.Say("نام کالا؟")
  name, err := s.AskText(2 * time.Minute)
  if err != nil {
   return
  }
  s.Say("تعداد؟")
  qty, err := s.AskInt(time.Minute)
  if err == nil && qty > 0 {
   s.Say("ثبت شد: " + name)
  }
 })
})
```

### `x/flow` — ویزارد چندمرحله‌ای ماندگار

```go
f := flow.New("reg").
 Text("name", "نام؟").Min(2).
 Int("age", "سن؟").Between(10, 99).
 Choice("plan", "پلن؟", "رایگان|free", "حرفه‌ای|pro").
 Text("note", "توضیح؟").Optional("رد کردن").
 When(func(d flow.Data) bool { return true }).
 Confirm("تأیید می‌کنید؟").
 Timeout(10 * time.Minute).
 Done(func(c *gobale.Ctx, d flow.Data) { c.Say("ثبت شد: " + d.String("name")) }).
 Mount(bot)
```

### `x/referral` — دعوت و زیرمجموعه‌گیری (سازگار با `Locker`)

```go
ref := referral.New(bot).OnJoin(func(c *gobale.Ctx, inviterID int64) {
 bot.Send(inviterID).Text("یک کاربر با لینک دعوت شما عضو شد!").Go()
}).Mount(homeHandler)

link := ref.Link(c.UserID())
st, _ := ref.Stats(ctx, c.UserID())
top, _ := ref.Top(ctx, 10)
```

- از قفل توزیع‌شدهٔ `gobale.Locker` روی `ref:invitee:<id>` و `ref:inviter:<id>` استفاده می‌کند و در صورت خطای خواندن `statsNS` به‌جای بازنشانی شمارنده خطا برمی‌گرداند.

### `x/support` — سیستم تیکتینگ چنداپراتوره (سازگار با `Locker`)

```go
sup := support.New(bot, support.Config{
 Agents:      []int64{1001, 1002}, // یا SupportGroup: -500
 AllowOwners: true,
 AutoOpen:    true, // یا اتصال دستی به bot.On().Msg().Do(sup.Handle)
 OnClose: func(t *support.Ticket, by int64, c *gobale.Ctx) {
  // هنگام بستن از طریق دکمهٔ sp.close، مقدار c غیر-nil است
 },
}).Mount()
```

امکانات:

- پذیرش امن تیکت با `sup.Claim(ctx, id, agentID)` — در صورت پذیرش قبلی توسط اپراتور دیگر، `support.ErrAlreadyClaimed` برمی‌گرداند و جلوی تصاحب تیکت را می‌گیرد.
- ذخیرهٔ `NoticeMsgs` روی تیکت و **ویرایش خودکار پیام سایر اپراتورها** (و حذف دکمهٔ «پذیرش تیکت») پس از پذیرش یا بسته شدن تیکت.
- ارجاع بین اپراتورها (`Assign`)، پاسخ با ریپلای (تغییر وضعیت به `waiting`)، بستن تیکت (`closed`)، گزارش فهرست تیکت‌ها (`List`) و قفل توزیع‌شدهٔ `gobale.Locker` روی تولید شماره تیکت و تغییر وضعیت آن.

### `x/pager` و `x/menu`

```go
list := pager.New("shop", pager.FromSlice(items)).PageSize(6).Cols(2).Mount(bot)
m := menu.New("main").
 Page("home", func(c *gobale.Ctx, v *menu.View) { v.Text("خانه").Go("تنظیمات", "settings") }).
 Page("settings", func(c *gobale.Ctx, v *menu.View) { v.Text("تنظیمات") }).
 Mount(bot)
```

### `x/widgets` و `x/fa`

- `widgets.Calendar("cal").OnPick(...).Mount(bot)` (تقویم جلالی کامل)
- `widgets.Numpad("pin").MaxLen(4).Mask().OnDone(...).Mount(bot)` (کی‌پد عددی بدون نیاز به سشن)
- `widgets.Stars("rate").Max(5).OnRate(...).Mount(bot)` (امتیازدهی ستاره‌ای)
- `widgets.MultiSelect("cats", "غذا|food", "نوشیدنی|drink").Min(1).OnDone(...).Mount(bot)` (چک‌باکس چندانتخابی بدون نیاز به سشن)
- `widgets.Bar(0.6, 10)` و `widgets.Percent(0.6, 10)`
- `x/fa`: `From(t)`، `Date.Time(loc)`، `Format(t, true)`، `Words(n)`، `Ago(t, now)`، `Money(n)`، `Digits(s)`، `IsLeap(y)`، `DaysIn(y, m)`.

### `x/users` و `x/acl`

- `reg := users.New(bot)` + `bot.On().Use(reg.Track())` برای نگهداری کاربران، آمار (`Stats`)، فهرست کاربران فعال (`IDs`) با بهره‌گیری خودکار از `gobale.BatchLoader` و علامت‌گذاری کاربران مسدودشده (`MarkBlocked`).
- `a := acl.New(bot, "mod", "admin")` برای نقش‌های سلسله‌مراتبی (`Grant`، `Revoke`، `Guard`، `Require`، `List`).

### `x/signed`

```go
s := signed.New(secret).TTL(time.Hour).Once().Store(bot.Store())
s.On(bot, "del", func(c *gobale.Ctx, args []string) { /* اقدام امن */ })
gobale.Btn("حذف").Data(s.MustSign(c.UserID(), "del", 42))
```

### `x/outbox` و `x/broadcast`

```go
q := outbox.New().Rate(25).Workers(4).Retries(3).Start(ctx)
b := broadcast.New(bot, q, reg).LockTTL(10 * time.Minute)
report, err := b.Run(ctx, "campaign-1", func(s *gobale.SendChain) *gobale.SendChain {
 return s.Text("اطلاعیه جدید")
})
if errors.Is(err, broadcast.ErrRunning) {
 // کمپین با همین id هم‌اکنون روی این یا نمونهٔ دیگری در حال اجرا است
}
```

پشتیبانی از ردیابی کاربران مسدودشده، ادامه از محل توقف پس از قطع و جلوگیری از اجرای هم‌زمان یک کمپین با قفل محلی + `gobale.Locker`.

### `x/schedule`، `x/orders` و `x/obs`

- **`x/schedule`:** زمان‌بند ماندگار (`At` / `After` / `Cancel`) و تکرارشونده (`Every` / `Daily`). در حالت چندنمونه‌ای با `gobale.OnceStore` (همراه بررسی قبلی `Load` برای `Cancel` بین‌نمونه‌ای) و fallback به `gobale.Locker` از اجرای تکراری جاب‌ها جلوگیری می‌کند و در خطاهای موقت با `nextTry` مجدداً تلاش می‌کند.
- **`x/orders`:** مدیریت کامل سفارش با قفل توزیع‌شده (`gobale.Locker`)، تأیید idempotent پرداخت، بازگشت وجه (`Refund`) و مغایرت‌گیری دوره‌ای با `inquireTransaction` (`StartReconciler`).
- **`x/obs`:** خروجی Prometheus (`/metrics`)، `/healthz`، `/readyz` و ارسال گزارش خطا به مالک (`obs.NewReporter`).

---

## 27. الگوهای آماده برای محیط تولید

### اسکلت یک سرویس واقعی چندنمونه‌ای (Webhook + Redis + Orders + Support + Obs)

```go
package main

import (
 "context"
 "net/http"
 "os"
 "strconv"
 "time"

 gobale "github.com/PHX-Go/GoBale/v2"
 "github.com/PHX-Go/GoBale/v2/store/redisstore"
 "github.com/PHX-Go/GoBale/v2/x/obs"
 "github.com/PHX-Go/GoBale/v2/x/orders"
 "github.com/PHX-Go/GoBale/v2/x/schedule"
 "github.com/PHX-Go/GoBale/v2/x/support"
 "github.com/PHX-Go/GoBale/v2/x/users"
)

func main() {
 gobale.LoadEnv()
 owner, _ := strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)

 conn := redisstore.Dial(os.Getenv("REDIS_ADDR"), redisstore.Options{
  Password: os.Getenv("REDIS_PASSWORD"),
 })
 st := redisstore.New(conn, 24*time.Hour).Prefix("prod:bot:")

 metrics := obs.New()
 bot := gobale.New(os.Getenv("BOT_TOKEN")).
  Name("shop-prod").
  Store(st).
  Owner(owner).
  Observer(metrics).
  OnError(obs.NewReporter(owner).OnError).
  CircuitBreaker(5, 30*time.Second).
  DistributedChatRate(1, 3).
  HandlerTimeout(15 * time.Second).
  ShutdownTimeout(20 * time.Second).
  LogJSON().
  AutoCommands().
  MustGo()
 metrics.Attach(bot)

 reg := users.New(bot)
 bot.On().Use(
  reg.Track(),
  gobale.DistributedRateLimit(500*time.Millisecond),
  gobale.CallbackDebounce(time.Second, "در حال پردازش..."),
 )

 sup := support.New(bot, support.Config{
  Agents:      []int64{owner},
  AllowOwners: true,
 }).Mount()

 ctx, cancel := context.WithCancel(context.Background())
 defer cancel()

 ord := orders.New(bot, orders.Config{
  ProviderToken: os.Getenv("WALLET_TOKEN"),
  OnPaid: func(o *orders.Order, c *gobale.Ctx) {
   _, _ = bot.Send(o.Chat).Text("✅ سفارش شما پرداخت شد.").Go()
  },
 }).Mount()
 ord.StartReconciler(ctx, 5*time.Minute, 2*time.Minute, 30*time.Minute)

 sched := schedule.New(bot).Attach()
 sched.Handle("reminder", func(ctx context.Context, payload string) {
  uid, _ := strconv.ParseInt(payload, 10, 64)
  _, _ = bot.Send(uid).Context(ctx).Text("⏰ یادآوری سفارش").Go()
 })

 bot.On().Msg().Do(sup.Handle)

 // پورت داخلی متریک و health check
 go func() { _ = http.ListenAndServe("127.0.0.1:9090", metrics.Handler()) }()

 // در صورت قرار گرفتن پشت Reverse Proxy (مثل Nginx/Caddy) از URL و Addr استفاده کنید
 if err := bot.Run().Webhook().URL(os.Getenv("WEBHOOK_URL")).Addr(":8443").Go(); err != nil {
  panic(err)
 }
}
```

### چک‌لیست پیش از انتشار نسخهٔ تولید

- اجرای `go vet ./...`، `go test -race ./...` و `go run ./cmd/gobalelint ./...`.
- اجرای `cmd/gobalesmoke` با توکن واقعی و چت آزمایشی.
- بررسی عدم ثبت `BOT_TOKEN` در مخزن گیت و فعال بودن `.gitignore` برای `.env`.
- تنظیم `HandlerTimeout` و `CircuitBreaker` برای جلوگیری از قفل شدن workerها در قطعی‌های موقت شبکه.
- قرار دادن `/metrics`، `/healthz` و `/readyz` فقط روی شبکهٔ داخلی (`127.0.0.1`).

---

## 28. خطاهای رایج و رفع سریع

| خطا / نشانه | علت | راه‌حل |
| --- | --- | --- |
| `No packages found for open file` در VS Code | ناهماهنگی کش `gopls`، باز شدن پوشهٔ اشتباه یا تفاوت `c:\` و `C:\` در ویندوز | اجرای `code .` از پوشهٔ ریشهٔ `GoBale`، آپدیت `gopls` و اجرای `Go: Restart Language Server` |
| `invalid use of ... in conversion to gobale.Row` | نوشتن `gobale.Row(slice...)` | در Go تبدیل نوع `...` نمی‌پذیرد؛ بنویسید `gobale.Row(slice)` |
| `ErrConflictingContent` | فراخوانی دو نوع محتوای متفاوت در یک زنجیره (مثلاً `Text` و `Photo`) | برای هر پیام فقط یک نوع محتوا انتخاب کنید |
| `ErrConflictingKeyboards` | استفادهٔ هم‌زمان از `Buttons` و `ReplyMenu` یا `RemoveMenu` | هر پیام فقط یک نوع کیبورد می‌تواند داشته باشد |
| `ErrCallbackDataTooLong` | `callback_data` بیشتر از ۶۴ بایت | شناسه‌ها را کوتاه کنید یا داده را در `Session`/`Store` بگذارید |
| `ErrInvalidButton` | دکمهٔ inline بدون اکشن، با چند اکشن، برچسب خالی یا URL غیراز HTTPS برای WebApp | دقیقاً یکی از `Data`/`URL`/`WebApp`/`Copy` را بدهید یا `.Disabled()` بگذارید |
| پیام‌های «ثبت تکراری» در لاگ | دو بار ثبت کردن یک `Cmd`/`Text`/`Regex`/`DeepLink`/`Callback` | برای مسیرهای دقیق ثبت بعدی، و برای مسیرهای ترتیبی ثبت قبلی برنده است |
| `ErrAlreadyClaimed` در `x/support` | تیکت قبلاً توسط اپراتور دیگری پذیرفته شده است | خطا را با `errors.Is(err, support.ErrAlreadyClaimed)` هندل کنید |
| `ErrRunning` در `x/broadcast` | کمپین با همان `id` همین الان در حال اجرا است | تا پایان اجرا صبر کنید یا `id` جدید بدهید |
| `gobalelint` خطایی نشان می‌دهد | زنجیره‌ای بدون `.Go()` / `.Do()` / `.DoE()` مانده است | متد پایانی را اضافه کنید تا درخواست واقعاً اجرا شود |

---

## 29. محدودیت‌های رسمی بله و ساختار پروژه

| مورد | حد مجاز |
| --- | --- |
| متن پیام و کپشن | ۱ تا ۴۰۹۶ کاراکتر (متن طولانی‌تر خودکار تکه می‌شود؛ کپشن آلبوم تا ۱۰۲۴) |
| `callback_data` | ۱ تا ۶۴ بایت |
| `copy_text` دکمه | ۱ تا ۲۵۶ کاراکتر |
| نام و توضیح دستور | نام ۲–۳۲ (لاتین/عدد/`_`)، توضیح ۱–۲۵۶ کاراکتر |
| آپلود multipart ربات | عکس ۱۰MB، سایر فایل‌ها ۵۰MB |
| ارسال از طریق URL | عکس ۵MB، سایر فایل‌ها ۲۰MB (در `sendDocument`: GIF/PDF/ZIP؛ در `sendVoice`: OGG تا ۱MB) |
| دانلود فایل از طریق ربات | تا ۲۰MB (اعتبار لینک حدود ۱ ساعت) |
| آپلود فایل در سفیر | تا ۵۰۰MB |
| حذف پیام | کمتر از ۴۸ ساعت پس از ارسال |
| آلبوم (`sendMediaGroup`) | ۲ تا ۱۰ تصویر یا ویدیو |
| پاسخ به `PreCheckoutQuery` | حداکثر ۱۰ ثانیه |
| فاکتور پرداخت | عنوان ۱–۳۲، توضیح ۱–۲۵۵، `payload` ۱–۱۲۸ بایت |
| پورت وب‌هوک | ۴۴۳ و ۸۸ |
| نام تاپیک / نام بات | تاپیک ۱–۶۴ کاراکتر؛ نام بات ۱–۶۴؛ توضیح ۵۱۲؛ توضیح کوتاه ۲۵۵ |

### ساختار پروژه

| مسیر | مسئولیت |
| --- | --- |
| `bot.go` `run.go` `dispatch.go` `executor.go` `lifecycle.go` `fleet.go` | ساخت بات، Polling/Webhook، صف ترتیبی، خاموشی امن، ناوگان چندباتی |
| `router.go` `command.go` `ctx.go` `middleware.go` `filters.go` `handler_err.go` `shortcuts.go` `typed.go` | مسیریابی، پرچم‌ها، کانتکست، میدل‌ور (شامل `CollectMediaGroup` ترتیبی)، فیلتر، خطادهی و دادهٔ تایپ‌دار |
| `send.go` `edit.go` `keyboard.go` `file.go` `files.go` | ارسال، ویرایش (`Textf`/`Captionf`/`T`)، کیبورد و مدیریت فایل |
| `chat.go` `pay.go` `commands.go` `profile.go` | مدیریت گروه/کانال، پرداخت، منوی دستورها، تاپیک و پروفایل |
| `safir.go` `business.go` `miniapp.go` `link.go` `format.go` `sep.go` `util.go` | سرویس‌های جانبی، پیوندها، قالب‌بندی، جداکننده و ابزارها |
| `session.go` `i18n.go` `record.go` `extend.go` `chatrate.go` `log.go` | سشن، ترجمه، ضبط/بازپخش، `Lister`/`BatchLoader`/`Locker`/`OnceStore`/مدارشکن، نرخ چت و لاگ |
| `transport.go` `call.go` `types.go` `errors.go` | لایهٔ انتقال HTTP، فراخوانی‌ها، انواع داده و خطاها |
| `store/sqlstore` `store/redisstore` | بک‌اندهای ذخیره‌سازی SQL (تراکنش در مهاجرت + `BatchLoader`) و Redis (`MGetClient` + `BatchLoader` + `AtomicClient`) |
| `gobaletest` | شبیه‌ساز تست آفلاین بات، کیبورد ریپلای و سفیر |
| `x/*` | افزونه‌های کاربردی (`conv`، `flow`، `pager`، `menu`، `widgets`، `fa`، `users`، `acl`، `referral`، `support`، `signed`، `outbox`، `broadcast`، `schedule`، `orders`، `obs`) |
| `cmd/gobale` `cmd/gobalelint` `cmd/gobalesmoke` | ساخت پروژه، لینتر تایپ‌محور و تست دود زنده |
| `examples/` و `docs/` | مثال‌های اجرایی (`echo`، `shop`، `miniapp`، `otp`، `postgres`، `redis`، `advanced`، `fleet`، `test1`) و مستندات |