# Eye Python SDK

The default SQLite queue preserves legacy flush behavior. With an Eye API server supporting `POST /ingest/receipts`, opt into receipt-aware delivery:

```python
from eye import EyeClient

client = EyeClient("https://eye.example", "API_KEY", "tenant-id",
                   "private/eye.sqlite3", receipt_aware_flush=True)
try:
    client.ensure_session()
    client.track("purchase", {"amount": 10})
    client.flush()
finally:
    client.close()
```

Use a dedicated queue path in an existing private directory for each endpoint and tenant, with one active writer. New queues record endpoint and tenant but do not store the API key. A nonempty older queue lacking ownership metadata is rejected in receipt-aware mode; drain it with its original configuration or explicitly clear it before opting in. Do not copy a queue between tenants.

The opt-in path uses at most 100 events from one session per admission, recognizes exact accepted/rejected counts, and looks up receipts after partial or ambiguous admission. Only confirmed IDs are deleted. An unresolved batch raises an error and remains in SQLite for a later flush, including after process restart. Use caller-controlled scheduling or opt into `start_auto_replay`; the SDK has per-request socket timeouts but not a total flush deadline. Receipt membership is not proof of materialization or payload equality. Queue count limits may evict oldest data. Optional byte/age limits are described below. There is no delivery guarantee, storage encryption, or multi-process locking.

`client.clear_queue()` deletes queued events, the cached session, and diagnostics from the local database while retaining queue ownership. It does not erase server-side data, filesystem remnants or backups.

## فارسی

### شروع و بررسی اتصال

برای آزمایش اتصال، پس از ساخت `EyeClient` طبق نمونه بالا با کلید کلاینت تنانت توسعه، شناسه نشست را از مقدار بازگشتی `ensure_session()` بگیرید. یک رویداد مجاز بفرستید و تخلیه را بررسی کنید:

```python
session_id = client.ensure_session()
client.track("setup_check", {})
client.flush()
# session_id is the SDK setup diagnostic's session ID
```
شناسه `session_id` و نام `setup_check` را در ابزار عیب‌یابی صفحه جزئیات همان تنانت وارد کنید. اگر طرح داده نام دیگری می‌خواهد، نام مجاز را در هر دو محل استفاده کنید. در پایان چرخه عمر کلاینت، `close()` را فراخوانی کنید. کلید مدیر یا کلید API را در ابزار عیب‌یابی وارد نکنید.

در این بررسی فقط مشاهده یک رویداد خام ذخیره‌شده تأیید می‌شود؛ نبود مشاهده ممکن است به علت صف، ساعت دستگاه یا سیاست طرح داده باشد و موفقیت یک رویداد تضمین تحویل همه رویدادها نیست.

### رفتار تحویل و صف

رفتار پیش‌فرض تخلیه صف SQLite تغییر نکرده است. برای سروری که مسیر `POST /ingest/receipts` دارد، گزینه `receipt_aware_flush=True` را فعال کنید. هر درخواست حداکثر ۱۰۰ رویداد یک نشست دارد؛ فقط شناسه‌های تأییدشده حذف می‌شوند. در پذیرش ناقص یا مبهم، رسید بررسی می‌شود و رویدادهای باقی‌مانده حتی پس از راه‌اندازی مجدد برای تخلیه بعدی حفظ می‌شوند. در صورت خطا، فراخواننده زمان تلاش بعدی را تعیین می‌کند؛ مهلت کلی تخلیه وجود ندارد؛ بازپخش اختیاری در بخش پایانی توضیح داده شده است. رسید تضمین ثبت نهایی یا برابری محتوا نیست.

برای هر تنانت و endpoint از مسیر خصوصی جداگانه با یک نویسنده فعال استفاده کنید. صف جدید به تنانت و endpoint متصل است و کلید API را ذخیره نمی‌کند. صف قدیمیِ دارای داده بدون اطلاعات مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا صریحاً پاک شود. محدودیت تعداد صف ممکن است قدیمی‌ترین داده را حذف کند؛ محدودیت بایت و سن، رمزنگاری و تضمین تحویل اضافه نشده‌اند.

فراخوانی `client.clear_queue()` رویدادها، نشست محلی و اطلاعات تشخیصی را پاک می‌کند اما مالکیت صف را حفظ می‌کند. این عملیات داده سرور، بقایای فایل یا نسخه پشتیبان را حذف نمی‌کند.

## Optional durable queue limits and backpressure

Set `max_queue_bytes` (serialized UTF-8 event-array bytes, not SQLite file size) and `max_event_age_ms` to enforce optional byte and age limits. Defaults are unset, so the existing count-only policy is unchanged. Oversized new events are counted as dropped without evicting existing fitting events. Oldest events can be evicted to satisfy the bounds. Expiry is enforced on track, diagnostics and flush, including between receipt chunks; there is no background timer. Deleting rows does not necessarily shrink the SQLite file or erase free pages and backups.

Receipt-aware mode persists valid transient Retry-After deadlines (delta seconds capped at 24 hours, or HTTP-date). Receipt lookup may still run to reconcile the current admission. Later admissions respect the saved deadline, including after process restart, and raise `ReceiptRetryDeferredError` with `not_before_ms`. The caller controls manual or scheduled retries, including the optional `start_auto_replay` loop.

## محدودیت اختیاری صف و فشار برگشتی

گزینه‌های `max_queue_bytes` (حجم UTF-8 آرایه رویدادهای JSON، نه حجم فایل SQLite) و `max_event_age_ms` سقف اختیاری حجم و عمر داده هستند. پیش‌فرض آنها تنظیم نشده است و محدودیت تعداد قبلی حفظ می‌شود. رویداد جدید بیش از حد بزرگ بدون حذف رویدادهای موجود کنار گذاشته می‌شود و شمار حذف‌ها ثبت می‌شود. انقضا هنگام افزودن، بررسی و تخلیه صف اعمال می‌شود، نه با زمان‌سنج پس‌زمینه. حذف ردیف‌ها تضمین کوچک‌شدن فایل SQLite یا پاک‌شدن صفحات آزاد و پشتیبان نیست.

در حالت بررسی رسید، مهلت معتبر Retry-After ثبت می‌شود (ثانیه با سقف ۲۴ ساعت یا تاریخ HTTP). بررسی رسید پذیرش فعلی همچنان ممکن است انجام شود. پذیرش بعدی حتی پس از راه‌اندازی مجدد تا مهلت ثبت‌شده به تعویق می‌افتد و خطای `ReceiptRetryDeferredError` شامل `not_before_ms` است. زمان‌بندی تلاش مجدد بر عهده برنامه است.

### HTTP redirects

Session, admission and receipt requests do not follow redirects. Configure the final API URL directly, including its HTTPS scheme. Redirects fail without discarding unconfirmed events. The SDK uses its own urllib opener with a ten-second socket timeout; it does not change the global redirect policy.

### تغییر مسیر HTTP

درخواست‌های نشست، پذیرش و رسید تغییر مسیر را دنبال نمی‌کنند. نشانی نهایی API با طرح HTTPS را مستقیم تنظیم کنید. خطای تغییر مسیر داده تأییدنشده را حذف نمی‌کند. SDK از opener مستقل urllib با مهلت سوکت ده ثانیه استفاده می‌کند و سیاست سراسری تغییر مسیر را عوض نمی‌کند.


### Automatic replay in asyncio applications

Inside a running event loop, call `task = client.start_auto_replay(5000, on_error=print)` to flush persisted events immediately and retry periodically. Enable `receipt_aware_flush=True` for selective receipt reconciliation. Cancel and await the task (handling `asyncio.CancelledError`) before closing the client. The loop uses the client's owning thread to preserve SQLite thread affinity; synchronous HTTP calls can block the event loop. This is not a background-thread or multi-process delivery guarantee. Use a single client per queue.

For new sessions, set `collect_device_info=False` to omit client-provided runtime metadata in both delivery modes. The default remains `{"runtime":"python"}`. This option does not change existing sessions, server-side IP/User-Agent policies, or manually supplied events.

برای نشست جدید، گزینهٔ `collect_device_info=False` فرادادهٔ محیط اجرای کلاینت را در هر دو حالت حذف می‌کند. پیش‌فرض `{"runtime":"python"}` حفظ می‌شود. نشست قبلی، سیاست IP و User-Agent سرور و رویداد دستی تغییر نمی‌کنند.
