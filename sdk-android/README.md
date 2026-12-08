# Eye Android SDK

`EyeClient` is the Android/Kotlin port of the web and Go SDK. It creates a tenant session with `POST /sessions`, batches events to `POST /ingest`, keeps a bounded buffer, persists the session ID in `SharedPreferences`, and supports `identify` traits.

```kotlin
val eye = EyeClient(this, EyeOptions(
    endpoint = "https://eye-api.example.com",
    apiKey = "TENANT_CLIENT_KEY",
    tenantId = "TENANT_ID",
))
eye.ensureSession { result -> result.getOrThrow() }
eye.track("screen_view", JSONObject().put("screen", "home"))
```

The API key must be the plaintext tenant client key returned by tenant creation/rotation; never use `ADMIN_KEY`, `API_KEY_SALT`, or the hashed database value.

## Receipt-aware delivery

Set `receiptAwareFlush = true` in `EyeOptions` when using an Eye API server supporting `POST /ingest/receipts`. Legacy acceptance behavior is the default. The opt-in mode sends at most 100 events of one session, uses exact acceptance counts, and queries receipt membership after ambiguous or partial admission. Confirmed IDs are removed and unresolved events retain their original JSON snapshots and IDs for later retries. The `flush { result -> ... }` overload reports completion; an overlapping call returns a failure without detaching another batch. The no-argument method remains best effort. Network connect/read timeouts are ten seconds each, not a total chunk deadline or automatic backoff. In receipt-aware mode, transient Retry-After hints defer later admissions (including subsequent chunks), while the current receipt lookup may finish. A manual flush before the deadline returns ReceiptRetryDeferredException with notBeforeMs; the deadline is in memory only.

Receipt-aware mode uses a new endpoint/tenant-scoped session cache key. The event queue remains memory-only: SharedPreferences session persistence is not offline event persistence. Buffer eviction or application termination can lose events. Receipt membership is not proof of materialization.

## فارسی

### شروع و بررسی اتصال

کلاینت را طبق نمونه Kotlin بالا با کلید واقعی کلاینت تنانت توسعه بسازید. پس از موفقیت ایجاد نشست، رویداد مجاز را ثبت کنید و از callback تخلیه برای بررسی نتیجه استفاده کنید:

```kotlin
eye.ensureSession { result ->
    val sessionId = result.getOrThrow()
    eye.track("setup_check", JSONObject()).getOrThrow()
    eye.flush { flushed ->
        flushed.getOrThrow()
        // sessionId is the SDK setup diagnostic's session ID
    }
}
```
خطاهای callback را در برنامه واقعی مدیریت کنید. در ابزار عیب‌یابی صفحه همان تنانت، `sessionId` و نام دقیق رویداد را وارد کنید. کلید مدیر، salt و مقدار هش‌شده پایگاه داده جایگزین کلید کلاینت نیستند. صف کلاینت معمولی حافظه‌ای است؛ برای صف پایدار از کلاینت جداگانه بخش بعد استفاده کنید.

در این بررسی فقط مشاهده یک رویداد خام ذخیره‌شده تأیید می‌شود؛ نبود مشاهده ممکن است به علت صف، ساعت دستگاه یا سیاست طرح داده باشد و موفقیت یک رویداد تضمین تحویل همه رویدادها نیست.

### رفتار تحویل و صف

گزینه `receiptAwareFlush = true` بررسی رسید را فعال می‌کند و رفتار پذیرش پیش‌فرض حفظ می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد؛ در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای اصلی رویدادهای باقی‌مانده برای تلاش بعدی حفظ می‌شود. نسخه دارای callback از `flush` نتیجه را گزارش می‌کند؛ تخلیه هم‌زمان رد می‌شود. مهلت اتصال و خواندن هرکدام ده ثانیه است، نه مهلت کلی دسته یا تأخیر خودکار. در حالت رسید، Retry-After پذیرش‌های بعدی را تا مهلت اعلام‌شده عقب می‌اندازد و بررسی رسید فعلی مجاز است. تخلیهٔ دستی پیش از مهلت خطای ReceiptRetryDeferredException با notBeforeMs می‌دهد؛ مهلت فقط در حافظه است.

در حالت بررسی رسید کلید نشست به endpoint و تنانت محدود می‌شود. صف رویداد همچنان فقط در حافظه است؛ ذخیره شناسه نشست به معنی ذخیره پایدار رویدادها نیست. حذف قدیمی‌ترین داده یا خاتمه برنامه می‌تواند باعث از دست رفتن داده شود. رسید تضمین ثبت نهایی نیست.

## Optional durable Android client

For restart-safe receipt-aware events, use the separate blocking `DurableEyeClient` on a background executor:

```kotlin
DurableEyeClient(context, DurableEyeOptions(
    endpoint = "https://eye-api.example.com",
    apiKey = tenantKey,
    tenantId = tenantId,
    queueKey = "analytics",
    maxQueueBytes = 1024 * 1024,
    maxEventAgeMs = 7L * 24 * 60 * 60 * 1000,
)).use { eye ->
    eye.ensureSession()
    eye.track("screen_view", JSONObject().put("screen", "home"))
    eye.flush()
}
```

The queue lives in the app-private no-backup directory; it is scoped to the endpoint, tenant and queue key (not the API key). Original event identities and JSON snapshots survive reopening. The temporary file is synced and replaced before advancing in-memory state. Same-process duplicate queue paths are rejected; assign each queue to only one process. No directory-fsync, physical-disk failure or encryption guarantee is made.

The count, UTF-8 event-array bytes (excluding metadata) and age defaults are 1000, 1 MiB and seven days. Oversized new events are dropped without evicting others. Expiry is enforced during operations, not a background timer. Confirmed receipts are committed per chunk; unresolved IDs remain subject to eviction. Observed transient Retry-After deadlines survive reopening. A failed flush can have partially confirmed events; use diagnostics to inspect the remaining count. The caller schedules manual/reconnect replay or opts into `startAutoReplay`; individual blocking network requests do not support caller cancellation. Network connect/read timeouts are ten seconds each, not a total chunk deadline.

`clearQueue()` clears local events, cached session and diagnostics while retaining scope. `close()` releases the local reservation without erasing data. Neither erases server data or filesystem remnants. The original memory-only `EyeClient` remains unchanged. JVM contract tests cover local file persistence, not Android device storage or power-loss behavior.

## صف پایدار اختیاری اندروید

کلاینت جداگانه `DurableEyeClient` به‌صورت همگام کار می‌کند و باید در نخ پس‌زمینه فراخوانی شود. صف در پوشه خصوصی بدون پشتیبان برنامه قرار می‌گیرد و به endpoint، تنانت و کلید صف متصل است، نه کلید API. شناسه و محتوای JSON اصلی پس از بازکردن مجدد حفظ می‌شوند. فایل موقت همگام و سپس جایگزین می‌شود. مسیر تکراری در همان فرایند رد می‌شود؛ هر صف تنها باید یک فرایند مالک داشته باشد. تضمین رمزنگاری، fsync پوشه یا خرابی دیسک وجود ندارد.

سقف پیش‌فرض تعداد، حجم UTF-8 آرایه رویداد (بدون سربار) و عمر به‌ترتیب ۱۰۰۰، ۱ میگابایت دودویی و هفت روز است. رویداد بزرگ بدون حذف سایر رویدادها کنار گذاشته می‌شود و انقضا هنگام عملیات اعمال می‌شود. رسیدهای تأییدشده برای هر دسته ثبت می‌شوند، موارد حل‌نشده برای تلاش بعدی باقی می‌مانند و مهلت Retry-After مشاهده‌شده پس از بازکردن مجدد حفظ می‌شود. برنامه باید بازپخش پس از راه‌اندازی یا اتصال مجدد را زمان‌بندی کند؛ زمان‌سنج تلاش مجدد و لغو فراخواننده وجود ندارد.

`clearQueue()` داده صف، نشست و اطلاعات تشخیصی را با حفظ محدوده حذف می‌کند. `close()` فقط رزرو مسیر را آزاد می‌کند. هیچ‌یک داده سرور یا بقایای فایل را حذف نمی‌کند. کلاینت حافظه‌ای قبلی تغییر نکرده است. آزمون JVM ذخیره محلی را بررسی می‌کند، نه رفتار دستگاه واقعی یا قطع برق.

### HTTP redirects

The built-in HTTP transport rejects redirects for credentialed session, admission and receipt requests. Configure the final HTTPS API URL directly. A redirect is an error and does not remove unconfirmed events. Custom transports must enforce the same policy. Loopback JVM/Dart tests verify the transport policy; native-device network behavior still requires verification.

### تغییر مسیر HTTP

انتقال HTTP داخلی تغییر مسیر درخواست‌های نشست، پذیرش و رسید را رد می‌کند. نشانی نهایی HTTPS را مستقیم تنظیم کنید. تغییر مسیر خطا محسوب می‌شود و رویداد تأییدنشده را حذف نمی‌کند. انتقال سفارشی نیز باید همین سیاست را اجرا کند. آزمون‌های محلی JVM و Dart سیاست انتقال را بررسی می‌کنند؛ رفتار شبکه دستگاه واقعی هنوز نیازمند بررسی است.


### Durable automatic replay

Call `val replay = client.startAutoReplay(5000)` to deliver persisted events immediately and retry on a private worker. Close `replay` to stop future attempts, or close the client to stop replay and release the queue. Close can wait for an active blocking request; perform shutdown off the UI thread. The app manages foreground lifecycle; this is not WorkManager or a guarantee of execution while suspended. One process owns each queue.

Both in-memory delivery modes snapshot nested JSON payloads and dimensions at Track time before modifying the buffer. Subsequent caller mutations cannot change the queued event. The existing flush lock and legacy whole-batch acknowledgement behavior remain unchanged.

در هر دو حالت حافظه‌ای، داده و ابعاد تودرتوی JSON هنگام Track و پیش از تغییر بافر ثابت می‌شوند. تغییر بعدی ورودی فراخواننده محتوای صف را تغییر نمی‌دهد. قفل تخلیه و تأیید کل دسته در حالت قدیمی تغییر نکرده‌اند.

Set `collectDeviceInfo = false` in either `EyeOptions` or `DurableEyeOptions` to omit client platform/runtime metadata for newly created sessions. Defaults are unchanged. Cached sessions, manual events and server-side IP/User-Agent policies are unaffected.

برای نشست جدید، `collectDeviceInfo = false` در `EyeOptions` یا `DurableEyeOptions` فرادادهٔ محیط اجرای کلاینت را حذف می‌کند. پیش‌فرض تغییر نکرده است. نشست قبلی، رویداد دستی و سیاست IP و User-Agent سرور تغییر نمی‌کنند.

Android memory-only legacy sessions now use endpoint- and tenant-scoped cache keys. Previously unscoped legacy entries are not automatically reused or deleted. Existing receipt-mode cache keys remain unchanged; changing the API key does not change either scoped key.

نشست قدیمی حافظه‌ای Android اکنون کلید ذخیرهٔ وابسته به endpoint و تنانت دارد. نشست قبلی بدون دامنه خودکار استفاده یا حذف نمی‌شود. کلید ذخیرهٔ حالت رسید تغییر نمی‌کند و چرخش کلید API دامنهٔ نشست را عوض نمی‌کند.

Overlapping in-memory session creation calls reuse the first successfully cached session on the serial executor. Failed creation can be retried; calls after close return an error through the completion callback. This is per client instance and does not cancel an already-started HTTP request.

در کلاینت حافظه‌ای، درخواست‌های هم‌زمان ایجاد نشست در اجراگر ترتیبی نخستین نشست موفق ذخیره‌شده را استفاده می‌کنند. ایجاد ناموفق قابل تکرار است و فراخوانی پس از بسته‌شدن خطا را از مسیر callback گزارش می‌کند. این هماهنگی فقط در هر نمونهٔ کلاینت است و درخواست HTTP شروع‌شده را لغو نمی‌کند.
