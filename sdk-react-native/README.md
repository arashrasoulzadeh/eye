# Eye React Native SDK

Build from source with `npm ci && npm run build`. Supply an AsyncStorage-compatible adapter and a unique key per endpoint/tenant:

```ts
const eye = new EyeReactNativeClient({
  endpoint: "https://eye.example",
  tenantId: "tenant-id",
  apiKey: "API_KEY",
  storage: AsyncStorage,
  storageKey: "eye-tenant-id",
  receiptAwareFlush: true,
});
await eye.ensureSession();
await eye.track("purchase", { amount: 10 });
await eye.flush();
```

Receipt-aware delivery is opt-in. The SDK batches up to 100 events of one session, checks exact acceptance counts, and uses the receipt endpoint for ambiguous or partial admission. Confirmed IDs are deleted from local storage; other events keep their original content and ID across restart. Incomplete flushes reject so the caller can schedule a later retry. The per-chunk abort budget is ten seconds when supported by the native fetch implementation. Receipt JSON is capped at 64 KiB before parsing; native fetch implementations without streams may buffer the response before JavaScript can check it.

One client/writer must own each storage key. New queues record endpoint and tenant, not the API key. Nonempty legacy queues without ownership metadata must be drained using their original configuration or cleared before opting in. Storage durability depends on the provided adapter. `await eye.clearQueue()` resets queued data, session and diagnostics without changing ownership. It does not erase server data or backups. The count cap may evict events; byte/age storage quotas, automatic backoff, cryptographic storage and multi-client coordination are not provided. Receipt membership is not proof of materialization.

## فارسی

حالت بررسی رسید با `receiptAwareFlush: true` فعال می‌شود. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای سایر رویدادها پس از راه‌اندازی مجدد حفظ می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. تلاش بعدی را فراخواننده زمان‌بندی می‌کند. مهلت لغو ده ثانیه به پشتیبانی fetch بومی وابسته است. پاسخ رسید قبل از تجزیه به ۶۴ کیلوبایت محدود می‌شود، اما برخی محیط‌های بومی ابتدا پاسخ را در حافظه بارگذاری می‌کنند.

برای هر تنانت و endpoint از کلید ذخیره‌سازی جداگانه با یک نویسنده استفاده کنید. صف جدید مالکیت را ثبت می‌کند و کلید API را ذخیره نمی‌کند. صف قدیمی بدون مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا پاک شود. `clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را پاک می‌کند و مالکیت را تغییر نمی‌دهد. تضمین تحویل، حذف نسخه پشتیبان، محدودیت بایت و سن و رمزنگاری اضافه نشده‌اند.
