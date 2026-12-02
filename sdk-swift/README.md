# Eye Swift SDK

Set `options.receiptAwareFlush = true` before creating `EyeClient` to opt into receipt-aware delivery against an Eye API server that supports `POST /ingest/receipts`. Legacy flush behavior remains the default.

Each admission chunk contains at most 100 events of one session. Exact accepted/rejected counts confirm the whole chunk; partial or ambiguous admission triggers receipt membership lookup. Only positively confirmed IDs are removed, and unresolved events retain the original ID and JSON snapshot for later manual or timer-driven flush. Simultaneous receipt-aware flushes return `EyeError.flushInProgress` rather than detaching another batch. Unresolved chunks fail with `EyeError.unconfirmed` or the underlying error. Response data is checked for a 64 KiB limit after URLSession buffering. Each request has a ten-second request timeout, not a total chunk deadline or automatic backoff.

The event queue is still memory-only; the existing key-value store persists session identity, not event payloads. Queue eviction, application termination and receipt expiry can cause data loss. No materialization or end-to-end delivery guarantee is provided.

## فارسی

گزینه `options.receiptAwareFlush = true` حالت بررسی رسید را فعال می‌کند و رفتار پیش‌فرض تغییر نمی‌کند. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای JSON اصلی رویدادهای باقی‌مانده برای تخلیه بعدی حفظ می‌شود. تخلیه هم‌زمان در حالت بررسی رسید رد می‌شود. مهلت هر درخواست ده ثانیه است، نه مهلت کلی دسته یا تأخیر خودکار.

صف رویداد هنوز فقط در حافظه است؛ ذخیره‌ساز موجود شناسه نشست را نگه می‌دارد نه محتوای رویدادها. حذف قدیمی‌ترین داده، خاتمه برنامه یا انقضای رسید ممکن است باعث از دست رفتن داده شود. تضمین ثبت نهایی یا تحویل سرتاسری وجود ندارد.
