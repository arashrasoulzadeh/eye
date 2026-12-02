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

Set `receiptAwareFlush = true` in `EyeOptions` when using an Eye API server supporting `POST /ingest/receipts`. Legacy acceptance behavior is the default. The opt-in mode sends at most 100 events of one session, uses exact acceptance counts, and queries receipt membership after ambiguous or partial admission. Confirmed IDs are removed and unresolved events retain their original JSON snapshots and IDs for later retries. The `flush { result -> ... }` overload reports completion; an overlapping call returns a failure without detaching another batch. The no-argument method remains best effort. Network connect/read timeouts are ten seconds each, not a total chunk deadline or automatic backoff.

Receipt-aware mode uses a new endpoint/tenant-scoped session cache key. The event queue remains memory-only: SharedPreferences session persistence is not offline event persistence. Buffer eviction or application termination can lose events. Receipt membership is not proof of materialization.

## فارسی

گزینه `receiptAwareFlush = true` بررسی رسید را فعال می‌کند و رفتار پذیرش پیش‌فرض حفظ می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد؛ در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای اصلی رویدادهای باقی‌مانده برای تلاش بعدی حفظ می‌شود. نسخه دارای callback از `flush` نتیجه را گزارش می‌کند؛ تخلیه هم‌زمان رد می‌شود. مهلت اتصال و خواندن هرکدام ده ثانیه است، نه مهلت کلی دسته یا تأخیر خودکار.

در حالت بررسی رسید کلید نشست به endpoint و تنانت محدود می‌شود. صف رویداد همچنان فقط در حافظه است؛ ذخیره شناسه نشست به معنی ذخیره پایدار رویدادها نیست. حذف قدیمی‌ترین داده یا خاتمه برنامه می‌تواند باعث از دست رفتن داده شود. رسید تضمین ثبت نهایی نیست.
