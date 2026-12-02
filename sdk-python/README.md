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

The opt-in path uses at most 100 events from one session per admission, recognizes exact accepted/rejected counts, and looks up receipts after partial or ambiguous admission. Only confirmed IDs are deleted. An unresolved batch raises an error and remains in SQLite for a later flush, including after process restart. Use caller-controlled retry scheduling; the SDK currently has per-request socket timeouts but not automatic backoff or a total flush deadline. Receipt membership is not proof of materialization or payload equality. Queue count limits may evict oldest data. No delivery guarantee, byte/age quota, encryption, or multi-process locking is added.

`client.clear_queue()` deletes queued events, the cached session, and diagnostics from the local database while retaining queue ownership. It does not erase server-side data, filesystem remnants or backups.

## فارسی

رفتار پیش‌فرض تخلیه صف SQLite تغییر نکرده است. برای سروری که مسیر `POST /ingest/receipts` دارد، گزینه `receipt_aware_flush=True` را فعال کنید. هر درخواست حداکثر ۱۰۰ رویداد یک نشست دارد؛ فقط شناسه‌های تأییدشده حذف می‌شوند. در پذیرش ناقص یا مبهم، رسید بررسی می‌شود و رویدادهای باقی‌مانده حتی پس از راه‌اندازی مجدد برای تخلیه بعدی حفظ می‌شوند. در صورت خطا، فراخواننده زمان تلاش بعدی را تعیین می‌کند؛ تأخیر خودکار و مهلت کلی تخلیه هنوز وجود ندارد. رسید تضمین ثبت نهایی یا برابری محتوا نیست.

برای هر تنانت و endpoint از مسیر خصوصی جداگانه با یک نویسنده فعال استفاده کنید. صف جدید به تنانت و endpoint متصل است و کلید API را ذخیره نمی‌کند. صف قدیمیِ دارای داده بدون اطلاعات مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا صریحاً پاک شود. محدودیت تعداد صف ممکن است قدیمی‌ترین داده را حذف کند؛ محدودیت بایت و سن، رمزنگاری و تضمین تحویل اضافه نشده‌اند.

فراخوانی `client.clear_queue()` رویدادها، نشست محلی و اطلاعات تشخیصی را پاک می‌کند اما مالکیت صف را حفظ می‌کند. این عملیات داده سرور، بقایای فایل یا نسخه پشتیبان را حذف نمی‌کند.
