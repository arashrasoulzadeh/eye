# Eye Swift SDK

Set `options.receiptAwareFlush = true` before creating `EyeClient` to opt into receipt-aware delivery against an Eye API server that supports `POST /ingest/receipts`. Legacy whole-batch acknowledgement remains the default. Both modes snapshot JSON at track time; if a snapshot cannot be encoded, track returns false. A failed legacy batch is returned ahead of newer buffered events, subject to the existing ring-buffer eviction policy. Timer and size-triggered flushes share the same in-flight exclusion as manual flushes.

Each admission chunk contains at most 100 events of one session. Exact accepted/rejected counts confirm the whole chunk; partial or ambiguous admission triggers receipt membership lookup. Only positively confirmed IDs are removed, and unresolved events retain the original ID and JSON snapshot for later manual or timer-driven flush. Simultaneous in-memory flushes in either mode return `EyeError.flushInProgress` rather than detaching another batch. Unresolved chunks fail with `EyeError.unconfirmed` or the underlying error. Response data is checked for a 64 KiB limit after URLSession buffering. Each request has a ten-second request timeout, not a total chunk deadline or automatic backoff.

The event queue is still memory-only; the existing key-value store persists session identity, not event payloads. Queue eviction, application termination and receipt expiry can cause data loss. No materialization or end-to-end delivery guarantee is provided.

## فارسی

### شروع و بررسی اتصال

برای آزمایش با کلاینت پایدار بخش بعد، روی اجراکننده پس‌زمینه، پس از ساخت `DurableEyeClient` با کلید کلاینت تنانت توسعه، این مراحل را انجام دهید:

```swift
let sessionId = try eye.ensureSession()
try eye.track(name: "setup_check")
let confirmed = try eye.flush()
```
شناسه `sessionId` و نام دقیق `setup_check` (یا نام مجاز انتخابی خود) را در ابزار عیب‌یابی همان تنانت وارد کنید. در برنامه واقعی خطاها را مدیریت کنید و در پایان `close()` را فراخوانی کنید. در کلاینت حافظه‌ای `EyeClient` نیز callback متد `ensureSession` شناسه نشست را برمی‌گرداند. از کلید مدیر استفاده نکنید و هیچ کلیدی را در فرم عیب‌یابی وارد نکنید.

در این بررسی فقط مشاهده یک رویداد خام ذخیره‌شده تأیید می‌شود؛ نبود مشاهده ممکن است به علت صف، ساعت دستگاه یا سیاست طرح داده باشد و موفقیت یک رویداد تضمین تحویل همه رویدادها نیست.

### رفتار تحویل و صف

گزینه `options.receiptAwareFlush = true` حالت بررسی رسید را فعال می‌کند و رفتار پیش‌فرض تغییر نمی‌کند. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای JSON اصلی رویدادهای باقی‌مانده برای تخلیه بعدی حفظ می‌شود. تخلیه هم‌زمان در هر دو حالت حافظه‌ای رد می‌شود. در هر دو حالت محتوای JSON هنگام track ثابت می‌شود و در صورت شکست کدگذاری، track مقدار false برمی‌گرداند. دستهٔ ناموفق قدیمی پیش از رویدادهای جدید بازگردانده می‌شود، با رعایت سیاست حذف بافر حلقوی. تأیید کل دسته همچنان رفتار پیش‌فرض حالت قدیمی است. مهلت هر درخواست ده ثانیه است، نه مهلت کلی دسته یا تأخیر خودکار.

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

This separate blocking client preserves original event IDs and JSON snapshots across reopening and uses atomic file replacement before reporting success. The caller must allocate a private directory and one process per queue path. Same-process duplicate paths are rejected. The queue is bound to the endpoint and tenant, not the API key. Default limits are 1,000 events, 1 MiB serialized UTF-8 event-array bytes (excluding metadata), and seven days. Oversized new events are dropped without evicting others. Expiry is enforced on queue operations, not a timer. Confirmed chunks commit before advancing and observed Retry-After deadlines survive reopening. The caller schedules startup/reconnect replay or opts into `startAutoReplay`. Use a background executor; do not call from a URLSession callback queue needed by the supplied session. Requests have a ten-second wait limit each; no caller cancellation or automatic backoff is included. Responses are size-checked after buffering. `clearQueue()` clears local events, cached session and diagnostics while retaining ownership. `close()` releases the local reservation. Neither erases server data, file remnants or backups. Atomic replacement is not a power-loss, directory-fsync, encryption or cross-process locking guarantee. The existing memory-only client is unchanged except for signed integer encoding support.

## صف پایدار اختیاری Swift

کلاینت جداگانه `DurableEyeClient` همگام است و باید در نخ پس‌زمینه اجرا شود، نه صف callback مورد نیاز URLSession. پوشه موجود خصوصی و بدون پشتیبان و یک فرایند برای هر مسیر تعیین کنید. صف به endpoint و تنانت متصل است نه کلید API؛ شناسه و JSON اصلی پس از بازکردن مجدد حفظ می‌شوند. جایگزینی فایل اتمی است اما تضمین قطع برق، fsync پوشه، رمزنگاری یا قفل بین فرایندها نیست. سقف پیش‌فرض ۱۰۰۰ رویداد، ۱ میگابایت دودویی آرایه UTF-8 بدون سربار و هفت روز است. رویداد بزرگ بدون حذف سایر رویدادها کنار گذاشته می‌شود و انقضا هنگام عملیات اعمال می‌شود. رسیدهای تأییدشده برای هر دسته ثبت می‌شوند و مهلت Retry-After پس از بازکردن مجدد حفظ می‌شود. برنامه بازپخش پس از راه‌اندازی و اتصال مجدد را زمان‌بندی می‌کند یا `startAutoReplay` را فعال می‌کند. مهلت انتظار هر درخواست ده ثانیه است؛ لغو فراخواننده و تأخیر خودکار وجود ندارد. `clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را با حفظ مالکیت حذف می‌کند و `close()` رزرو مسیر را آزاد می‌کند. هیچ‌یک داده سرور یا بقایای فایل و پشتیبان را حذف نمی‌کنند.

### HTTP redirects

Both Swift clients reject HTTP redirects for credentialed session, ingestion and receipt requests. Configure the final HTTPS API URL directly. Redirect failures retain unconfirmed events subject to the queue limits. The SDK creates an owned URLSession using the configuration of the supplied session, including configured URLProtocol classes, and installs its own redirect-rejecting delegate. The supplied session itself is not modified. Its custom delegate, delegate queue and connection pool are not reused; custom delegate-based authentication or certificate handling is therefore not supported through this initializer. The SDK uses the platform's default trust evaluation. Tests verify delegate rejection and response handling; physical iOS device validation remains outstanding.

### تغییر مسیر HTTP

هر دو کلاینت Swift تغییر مسیر HTTP را در درخواست نشست، پذیرش و رسید رد می‌کنند. نشانی نهایی HTTPS را مستقیم تنظیم کنید. رویداد تأییدنشده طبق محدودیت صف باقی می‌ماند. SDK یک URLSession مستقل با تنظیمات نشست ورودی، شامل کلاس‌های URLProtocol، و delegate مخصوص رد تغییر مسیر ایجاد می‌کند. نشست ورودی تغییر نمی‌کند؛ delegate سفارشی، صف delegate و pool اتصال آن استفاده نمی‌شود. احراز هویت یا اعتبارسنجی گواهی مبتنی بر delegate سفارشی با این سازنده پشتیبانی نمی‌شود و اعتبارسنجی پیش‌فرض سیستم به کار می‌رود. آزمون‌ها رد تغییر مسیر و پردازش پاسخ را می‌سنجند؛ بررسی دستگاه واقعی iOS هنوز انجام نشده است.


### Durable automatic replay

Call `let stop = try client.startAutoReplay(interval: 5)` for immediate delivery and periodic retries on a serial worker. Call `stop()` when leaving the foreground, or `client.close()` when disposing the client. An active or already dispatched flush may finish; shutdown can wait for blocking network I/O. Callbacks run on the replay worker. This does not schedule iOS background tasks or guarantee suspended-app execution. Use one process per queue path.

The in-memory receipt-aware client now honors transient Retry-After advisories between admission chunks and across flush calls. Current receipt lookup can finish; a subsequent admission before the deadline returns EyeError.retryDeferred with the epoch millisecond deadline. The advisory is not persisted by the in-memory client. The durable client continues persisting deadlines. Legacy delivery is unchanged.

کلاینت حافظه‌ای بررسی رسید اکنون Retry-After موقت را بین دسته‌ها و تخلیه‌ها رعایت می‌کند. بررسی رسید فعلی می‌تواند تمام شود؛ پذیرش بعدی پیش از مهلت خطای EyeError.retryDeferred همراه زمان میلی‌ثانیه‌ای می‌دهد. مهلت حافظه‌ای ذخیره نمی‌شود؛ کلاینت پایدار همچنان آن را ذخیره می‌کند. رفتار قدیمی تغییر نکرده است.

The memory-only client's `storageKey` now acts as a namespace scoped to the exact collector endpoint and tenant in both delivery modes. Rotating the API key does not invalidate the scoped cached session. Old unscoped entries are not automatically adopted or deleted: upgrading creates a fresh session unless the caller explicitly restores a verified session ID with `setSessionId`. Keep the endpoint spelling stable to reuse cached sessions. Durable queue ownership is unchanged.

در کلاینت حافظه‌ای، `storageKey` اکنون فضای نام وابسته به endpoint دقیق و تنانت در هر دو حالت است. چرخش کلید API نشست ذخیره‌شده را تغییر نمی‌دهد. نشست قدیمی بدون دامنه خودکار استفاده یا حذف نمی‌شود؛ ارتقا نشست جدید می‌سازد مگر اینکه فراخواننده شناسهٔ تأییدشده را با `setSessionId` بازیابی کند. مالکیت صف پایدار تغییر نمی‌کند.

Concurrent `ensureSession` calls on one memory-only Swift client now share a single session request. An explicit `setSessionId` during creation takes precedence over the pending response; all existing waiters receive the restored ID when that response finishes. This does not deduplicate session creation across separate client instances or cancel an already-started server request.

در کلاینت حافظه‌ای Swift، فراخوانی هم‌زمان `ensureSession` یک درخواست مشترک ایجاد می‌کند. اگر هنگام ایجاد نشست، `setSessionId` فراخوانی شود، شناسهٔ بازیابی‌شده بر پاسخ شبکه اولویت دارد؛ منتظران پس از پایان پاسخ همان شناسه را دریافت می‌کنند. این رفتار میان نمونه‌های جداگانهٔ کلاینت هماهنگی ایجاد نمی‌کند و درخواست شروع‌شدهٔ سرور را لغو نمی‌کند.
