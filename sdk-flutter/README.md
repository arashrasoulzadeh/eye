# Eye Flutter SDK

```dart
final eye = EyeClient(
  endpoint: 'https://eye.example',
  apiKey: 'API_KEY',
  tenantId: 'tenant-id',
  queuePath: '/private/app-directory/eye-queue.json',
  receiptAwareFlush: true,
);
await eye.ensureSession();
await eye.track('purchase', payload: {'amount': 10});
await eye.flush();
```

Receipt-aware delivery is opt-in. The SDK sends up to 100 events from one session, verifies exact acceptance or queries receipt membership after ambiguous/partial admission, and persists removal of only confirmed IDs. Errors leave unresolved events in local storage for a later caller-controlled retry, including across restart. The default HTTP adapter bounds receipt response bodies; custom adapters may buffer bodies before validation. There is no automatic retry budget or cancellation contract for arbitrary transports.

Use a separate private queue file for each endpoint and tenant, with one active writer. Newly created queues are bound to endpoint and tenant, not the API key. Unbound nonempty legacy data must be drained using its original configuration or cleared before opting in. `await eye.clearQueue()` deletes local queued events, cached session and diagnostics, retaining ownership. This does not erase server data, backups or filesystem remnants. The count cap may evict events; byte/age storage quotas, encryption, power-loss guarantees and multi-process locks are not provided. Receipt membership is not proof of materialization.

## فارسی

حالت بررسی رسید با گزینه `receiptAwareFlush: true` فعال می‌شود. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای سایر رویدادها برای تلاش بعدی حتی پس از راه‌اندازی مجدد حفظ می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. فراخواننده زمان تلاش بعدی را تعیین می‌کند؛ تأخیر خودکار و قرارداد لغو برای همه انتقال‌ها وجود ندارد.

برای هر تنانت و endpoint فایل خصوصی جداگانه با یک نویسنده استفاده کنید. صف جدید مالکیت را ثبت می‌کند و کلید API را ذخیره نمی‌کند. صف قدیمی بدون مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا پاک شود. `clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را پاک می‌کند و مالکیت را تغییر نمی‌دهد. تضمین تحویل، حذف نسخه پشتیبان، محدودیت بایت و سن و رمزنگاری اضافه نشده‌اند.
