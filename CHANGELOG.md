# Changelog

## v2.2.0

### تغییرات ناسازگار

- مسیر ماژول `github.com/PHX-Go/GoBale/v2` شد (الزام Go برای نسخهٔ ۲).
- رشتهٔ معمولی دیگر فایل محلی را آپلود نمی‌کند؛ از `FilePath` استفاده کنید.
- `FileReader` تکرار خودکار ندارد و استفادهٔ دوباره `ErrReaderConsumed` می‌دهد.

### رفع باگ

- حفظ زنجیرهٔ خطا (`errors.Is`/`errors.As`) همراه با پنهان ماندن توکن؛ مدارشکن همچنان timeoutها را خرابی می‌شمارد.
- `x/outbox`: timeout مبهم دوباره ارسال نمی‌شود؛ شکست در اتصال تکرار می‌شود.
- جدا شدن کلیدهای `DistributedRateLimit` و `CallbackDebounce` هر نمونه.
- `x/orders`: رسیدگی به وضعیت‌های `refunded` و `partially_refunded` و ذخیرهٔ شناسهٔ پرداخت در `Reconcile`.

### قابلیت‌های جدید

- `Pay().Refund` / `RefundStar`، `Orders.Refund`، `bot.Wallet` (موجودی، تاریخچه، تسویه، استعلام، برداشت روزانه).
- `bot.Stickers` (آپلود، ساخت و افزودن به استیکرست)، `AlbumChain.VideoMeta`، `PollChain.AckAfterHandle`.
- بررسی `gofmt` در CI و پشتیبانی متدهای جدید در `gobaletest`.

## v2.1.0

### هسته و یکدستی API

- افزودن `Textf`، `Captionf` و `T` (ترجمهٔ `I18n`) به `EditChain` هماهنگ با `SendChain`.
- اجرای کالبک `CollectMediaGroup` داخل mailbox همان چت (`executor`) برای حذف race روی `Session` در پیام‌های متوالی.
- افزودن هشدار `dupWarnFirst` برای ثبت تکراری مسیرهای `DeepLink`، `Regex` و `Callback` پارامتری در `router.go`.
- افزودن jitter (`math/rand/v2`) به `DistributedChatRate` و ثبت هشدار یک‌بارهٔ `slog` هنگام fallback به محدودکنندهٔ محلی.

### ذخیره‌سازی، مقیاس و تراکنش

- افزودن رابط اختیاری `gobale.BatchLoader` (`LoadAll`) روی `Store` برای حذف الگوی N+1 و پیاده‌سازی آن روی `MemoryStore`، `sqlstore` و `redisstore` (با رابط اختیاری `MGetClient` و دستور `MGET` در دسته‌های ۵۰۰ تایی).
- استفادهٔ خودکار `x/users` از `gobale.BatchLoader` در `IDs` و `Stats` (با بازگشت به `Lister` در صورت نبود).
- اجرای هر گام مهاجرت در `sqlstore.Migrate()` (DDL + درج نسخه) درون تراکنش روی PostgreSQL و SQLite.

### ایمنی چندنمونه‌ای (Multi-Instance) در افزونه‌ها

- **`x/support`:** افزودن `Claim` (جلوگیری از تصاحب تیکت قبلاً پذیرفته‌شده با `ErrAlreadyClaimed`)، `ErrTicketClosed` و `ErrLockTimeout`، استفاده از `gobale.Locker` روی قفل‌های `ticket`/`user`/`seq`، ارسال `c` واقعی به `OnClose` در کالبک `sp.close` و ذخیره/ویرایش خودکار پیام‌های `NoticeMsgs` سایر اپراتورها پس از پذیرش یا بستن تیکت.
- **`x/referral`:** استفاده از `gobale.Locker` روی قفل‌های `invitee`/`inviter` در `Record()`، افزودن `ErrLockTimeout` و جلوگیری از بازنشانی شمارندهٔ دعوت‌کننده هنگام خطای خواندن `statsNS`.
- **`x/schedule`:** جلوگیری از اجرای تکراری جاب‌های یک‌بارمصرف با `gobale.OnceStore` (همراه بررسی قبلی `Load` برای پشتیبانی از `Cancel` بین‌نمونه‌ای) و fallback به `gobale.Locker`، زمان‌بندی مجدد خطاهای موقت با `nextTry` و حذف تکرار اسلات در جاب‌های تکرارشوندهٔ `Every`/`Daily`.
- **`x/broadcast`:** جلوگیری از اجرای هم‌زمان یک کمپین با `id` یکسان از طریق قفل محلی و `gobale.Locker` (`LockTTL` و `ErrRunning`).

### تست‌ها، مثال‌ها و تمیزکاری

- افزودن تست‌های `Claim`/عدم تصاحب تیکت/`OnClose` ctx/`Locker` در `x/support/support_test.go`، تست `Locker` و خطای `statsNS` در `x/referral/referral_test.go`، تست‌های چندنمونه‌ای `OnceStore`/`Locker` و لغو بین‌نمونه‌ای در `x/schedule/schedule_test.go` و تست‌های `EditChain.Textf`/`Captionf`/`T`، `CollectMediaGroup` داخل mailbox و `dupWarnFirst` در `features_v2_test.go`.
- افزودن `ftx` در `store/sqlstore/sqlstore_test.go` برای پشتیبانی از `BeginTx` در درایور ساختگی.
- اصلاح `examples/test1/main.go`، بررسی خطای خروجی `bot.Run().Polling().Go()` در `examples/echo` و `examples/shop` و حذف کدهای بی‌مصرف در `x/menu/menu.go`، `x/widgets/widgets.go` و `core_test.go`.

### هسته و ایمنی API

- بازنویسی ماژولار بر پایهٔ آخرین مستندات رسمی API بله با سبک dot/fluent و بدون وابستگی خارجی.
- اعتبارسنجی زودهنگام پیش از ارسال: خطای تعارض محتوا و کیبورد، بررسی دکمه‌های inline (دقیقاً یک اقدام)، محدودیت طول متن/کپشن در ارسال و ویرایش، اعتبارسنجی موقعیت و مخاطب، راهنمای توکن خالی و `panic` هنگام ثبت نادرست مسیر در راه‌اندازی.
- میان‌برهای رابط کاربری (`Show`، `Say`، `Toast`، `Alert` و `Row`)، `ForwardTo`، `CopyTo`، `CtxGet[T]` و خروج مستقیم از چت (`bot.Leave` و `c.Leave`).
- پشتیبانی از تمدید خودکار وضعیت فعالیت (`KeepAction`، `KeepTyping`، `WithAction`، `WithTyping`) و استخراج دقیق موجودیت‌های متن بر پایهٔ UTF-16 (`EntityText`، `ContentEntities`، `Mentions`، `Commands`).
- جداکنندهٔ مرکزی پیام‌ها (`Separator`، `SeparatorText`، `SeparatorAuto`، جانگهدار `{sep}`، `c.Sep()`، `bot.Sep()`).
- مدیریت خطای handlerها (`E`، `DoE`، `UserErr`، `OnHandlerError`، `ErrorReply`)، فیلترهای ترکیبی (`Filter`، `When`، `Unless`، `If`) و داده‌های callback تایپ‌دار (`NewData[T]`).

### مسیریابی و میدل‌ور

- دستورها فقط در صورت ثبت بودن دستور شناخته می‌شوند؛ `DeepLink` برای `/start <param>`، `Unknown` برای دستورات ثبت‌نشده (با اولویت `State` بر `Unknown`)، `UnknownCallback` برای دکمه‌های بی‌مسیر، `TopicCreated` برای پیام سرویس تاپیک، `Prefixes` دلخواه و پرچم‌های اعلام‌شده (`Flag`، `StrictFlags`، `OnFlagError`).
- تطبیق جایگزین با ارقام نرمال‌شده در `Text`/`Regex`، گزینهٔ اختیاری `Builder.NormalizeDigits()` و پذیرش ارقام فارسی در `Session.Int*` و آرگومان‌ها.
- میدل‌ورهای `CollectMediaGroup` (تجمیع آلبوم ورودی با `MediaGroupID`)، `CallbackDebounce` (جلوگیری از کلیک تکراری دکمه، سازگار با `OnceStore`) و `DistributedRateLimit`.

### پایداری، لاگ و مقیاس چندسروری

- سیستم لاگ یکپارچه با `log/slog` (`c.Log()`، `LogLevel`، `LogJSON`، `Quiet`، `SlowHandler` و حذف خودکار توکن).
- خاموشی امن با ترتیب drain ← ack offset ← هوک‌های `Stop` (با API فعال) ← حذف `Temp` ← لغو context ← بستن اتصال‌ها و Store؛ پشتیبانی از `Ctrl+C` دوم اجباری، `ShutdownTimeout`، `HandlerTimeout`، `KeepTempOnStop` و پاسخ `503` در وب‌هوک.
- حذف تکرار آپدیت (`dedupe`)، حفظ ترتیب پردازش هر چت، `ChatRate` و `DistributedChatRate`، رابط‌های `Locker` و `OnceStore` روی `Store`، `CircuitBreaker`، ناظرهای `Observer` و `ContextObserver`، ضبط و بازپخش آپدیت‌ها (`Recorder`/`Replay`) و اجرای چند بات (`Fleet` و `Name`).

### ذخیره‌سازی، چندزبانگی و سرویس‌های بله

- رابط `Store` دارای `ctx` به همراه `MemoryStore` (TTL پیش‌فرض ۲۴ ساعت)، `FileStore`، `sqlstore` (PostgreSQL، SQLite و MySQL به همراه مهاجرت نسخه‌دار و `SchemaVersion`)، `redisstore` (کلاینت داخلی RESP2 با `SCAN`، `SetNX` و Lua `EVAL` برای `Locker` و `OnceStore`)، قابلیت `Lister` و فضاهای نام رزروشدهٔ بدون انقضا (`Namespace`).
- چندزبانگی (`NewI18n`، `LoadJSON`، `LoadFS`، `c.T`، `c.SetLang`) و خواندن فایل تنظیمات (`LoadEnv`).
- پوشش کامل متدهای بله: `sendSticker` (شامل `.tgs`)، `ActionChooseSticker`، `Profile()` (`setMyName`/`Description`/`ShortDescription`/`ProfilePhoto`/`Settings`)، `WebhookInfo`/`DeleteWebhook`، `Topics`، `AskReview`، `Business()`، `MiniApp` (همراه `ChatType`/`ChatInstance`)، پرداخت کیف‌پولی (`SendInvoice`، `Link`، `PreCheckout`، `Inquire`) و `Safir` (آپلود استریمی تا ۵۰۰MB، OTP عددی، قالب‌ها و پیام رمزدار).

### افزونه‌ها، مثال‌ها و ابزارها

- `gobaletest` (شبیه‌ساز آفلاین بات، کیبورد ریپلای و سرور تست `NewSafir`)، تست‌های یکپارچه‌سازی `//go:build integration` برای Redis و SQL، `cmd/gobale` (قالب‌های `basic`، `support`، `shop`)، لینتر تایپ‌محور `cmd/gobalelint` (`go/types`) و `cmd/gobalesmoke` (تست دود زنده روی سرور بله).
- پکیج‌های استاندارد `x/*`: `x/conv`، `x/flow`، `x/pager`، `x/menu`، `x/widgets` (تقویم جلالی، کی‌پد، ستاره، `MultiSelect`، نوار پیشرفت)، `x/fa`، `x/users`، `x/acl`، `x/referral`، `x/support`، `x/signed` (با پشتیبانی از `OnceStore`)، `x/outbox`، `x/broadcast`، `x/schedule`، `x/orders` (با پشتیبانی از `Locker`) و `x/obs`.
- مثال‌های `examples/advanced`، `examples/fleet` و `examples/redis` (آداپتور `go-redis` برای Standalone، Sentinel و Cluster) همراه با پیکربندی کامل CI.
- انتشار تحت مجوز MIT (`LICENSE`).
