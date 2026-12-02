# Eye Swift SDK

Set `options.receiptAwareFlush = true` before creating `EyeClient` to opt into receipt-aware delivery against an Eye API server that supports `POST /ingest/receipts`. Legacy flush behavior remains the default.

Each admission chunk contains at most 100 events of one session. Exact accepted/rejected counts confirm the whole chunk; partial or ambiguous admission triggers receipt membership lookup. Only positively confirmed IDs are removed, and unresolved events retain the original ID and JSON snapshot for later manual or timer-driven flush. Simultaneous receipt-aware flushes return `EyeError.flushInProgress` rather than detaching another batch. Unresolved chunks fail with `EyeError.unconfirmed` or the underlying error. Response data is checked for a 64 KiB limit after URLSession buffering. Each request has a ten-second request timeout, not a total chunk deadline or automatic backoff.

The event queue is still memory-only; the existing key-value store persists session identity, not event payloads. Queue eviction, application termination and receipt expiry can cause data loss. No materialization or end-to-end delivery guarantee is provided.

## فارسی

گزینه `options.receiptAwareFlush = true` حالت بررسی رسید را فعال می‌کند و رفتار پیش‌فرض تغییر نمی‌کند. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای JSON اصلی رویدادهای باقی‌مانده برای تخلیه بعدی حفظ می‌شود. تخلیه هم‌زمان در حالت بررسی رسید رد می‌شود. مهلت هر درخواست ده ثانیه است، نه مهلت کلی دسته یا تأخیر خودکار.

صف رویداد هنوز فقط در حافظه است؛ ذخیره‌ساز موجود شناسه نشست را نگه می‌دارد نه محتوای رویدادها. حذف قدیمی‌ترین داده، خاتمه برنامه یا انقضای رسید ممکن است باعث از دست رفتن داده شود. تضمین ثبت نهایی یا تحویل سرتاسری وجود ندارد.

## Optional durable client

```swift
// On a background executor, using a private existing non-backed-up directory:
let options = DurableEyeClient.Options(
    endpoint: "https://eye-api.example.com",
    apiKey: tenantKey, tenantId: tenantID,
    queueFile: privateDirectory.appendingPathComponent("eye-queue.json"))
let eye = try DurableEyeClient(options: options)
defer { eye.close() }
try eye.ensureSession()
try eye.track(name: "screen_view")
let confirmed = try eye.flush()
```

This separate blocking client preserves original event IDs and JSON snapshots across reopening and uses atomic file replacement before reporting success. The caller must allocate a private directory and one process per queue path. Same-process duplicate paths are rejected. The queue is bound to the endpoint and tenant, not the API key. Default limits are 1,000 events, 1 MiB serialized UTF-8 event-array bytes (excluding metadata), and seven days. Oversized new events are dropped without evicting others. Expiry is enforced on queue operations, not a timer. Confirmed chunks commit before advancing and observed Retry-After deadlines survive reopening. The caller schedules startup/reconnect replay. Use a background executor; do not call from a URLSession callback queue needed by the supplied session. Requests have a ten-second wait limit each; no caller cancellation or automatic backoff is included. Responses are size-checked after buffering. `clearQueue()` clears local events, cached session and diagnostics while retaining ownership. `close()` releases the local reservation. Neither erases server data, file remnants or backups. Atomic replacement is not a power-loss, directory-fsync, encryption or cross-process locking guarantee. The existing memory-only client is unchanged except for signed integer encoding support.

## صف پایدار اختیاری Swift

کلاینت جداگانه `DurableEyeClient` همگام است و باید در نخ پس‌زمینه اجرا شود، نه صف callback مورد نیاز URLSession. پوشه موجود خصوصی و بدون پشتیبان و یک فرایند برای هر مسیر تعیین کنید. صف به endpoint و تنانت متصل است نه کلید API؛ شناسه و JSON اصلی پس از بازکردن مجدد حفظ می‌شوند. جایگزینی فایل اتمی است اما تضمین قطع برق، fsync پوشه، رمزنگاری یا قفل بین فرایندها نیست. سقف پیش‌فرض ۱۰۰۰ رویداد، ۱ میگابایت دودویی آرایه UTF-8 بدون سربار و هفت روز است. رویداد بزرگ بدون حذف سایر رویدادها کنار گذاشته می‌شود و انقضا هنگام عملیات اعمال می‌شود. رسیدهای تأییدشده برای هر دسته ثبت می‌شوند و مهلت Retry-After پس از بازکردن مجدد حفظ می‌شود. برنامه بازپخش پس از راه‌اندازی و اتصال مجدد را زمان‌بندی می‌کند. مهلت انتظار هر درخواست ده ثانیه است؛ لغو فراخواننده و تأخیر خودکار وجود ندارد. `clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را با حفظ مالکیت حذف می‌کند و `close()` رزرو مسیر را آزاد می‌کند. هیچ‌یک داده سرور یا بقایای فایل و پشتیبان را حذف نمی‌کنند.
