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

One client/writer must own each storage key. New queues record endpoint and tenant, not the API key. Nonempty legacy queues without ownership metadata must be drained using their original configuration or cleared before opting in. Storage durability depends on the provided adapter. `await eye.clearQueue()` resets queued data, session and diagnostics without changing ownership. It does not erase server data or backups. The count cap may evict events; optional byte/age limits and automatic backoff are described below. Cryptographic storage and multi-client coordination are not provided. Receipt membership is not proof of materialization.

## فارسی

### شروع و بررسی اتصال

برای شروع، SDK را با `npm ci && npm run build` بسازید و یک ذخیره‌ساز سازگار با AsyncStorage و کلید ذخیره‌سازی جداگانه طبق نمونه بالا فراهم کنید. با کلید کلاینت تنانت توسعه:

```ts
const sessionId = await eye.ensureSession();
await eye.track("setup_check", {});
await eye.flush();
```
در ابزار عیب‌یابی صفحه جزئیات همان تنانت، `sessionId` و نام `setup_check` (یا نام مجاز انتخابی خود) را وارد کنید. کلید مدیر را در برنامه موبایل قرار ندهید؛ کلید API نیز در فرم عیب‌یابی لازم نیست.

در این بررسی فقط مشاهده یک رویداد خام ذخیره‌شده تأیید می‌شود؛ نبود مشاهده ممکن است به علت صف، ساعت دستگاه یا سیاست طرح داده باشد و موفقیت یک رویداد تضمین تحویل همه رویدادها نیست.

### رفتار تحویل و صف

حالت بررسی رسید با `receiptAwareFlush: true` فعال می‌شود. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای سایر رویدادها پس از راه‌اندازی مجدد حفظ می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. تلاش بعدی را فراخواننده زمان‌بندی می‌کند. مهلت لغو ده ثانیه به پشتیبانی fetch بومی وابسته است. پاسخ رسید قبل از تجزیه به ۶۴ کیلوبایت محدود می‌شود، اما برخی محیط‌های بومی ابتدا پاسخ را در حافظه بارگذاری می‌کنند.

برای هر تنانت و endpoint از کلید ذخیره‌سازی جداگانه با یک نویسنده استفاده کنید. صف جدید مالکیت را ثبت می‌کند و کلید API را ذخیره نمی‌کند. صف قدیمی بدون مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا پاک شود. `clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را پاک می‌کند و مالکیت را تغییر نمی‌دهد. تضمین تحویل، حذف نسخه پشتیبان و رمزنگاری وجود ندارد. محدودیت اختیاری بایت و سن در بخش بعد توضیح داده شده است.

## Optional queue and retry limits

Configure `maxQueueBytes` (UTF-8 bytes of the JSON events array, not storage overhead) and `maxEventAgeMs` to bound local data. Oversized new events are dropped without evicting other events; expiry and quota drops are included in diagnostics. Bounds apply when enqueueing and before flush/diagnostics; expiry is not a background timer. Old data in backups is not erased.

With `receiptAwareFlush: true`, optionally supply `receiptRetry: { maxRetries: 2, baseDelayMs: 250, maxDelayMs: 5000, maxElapsedMs: 30000 }`. This enables capped exponential jitter for transient failures and unresolved events, with a total retry count and elapsed budget per active flush. The SDK respects server Retry-After deadlines across successive flushes and reopening the same durable queue, throwing `ReceiptRetryDeferredError` with `notBefore` when deferred. A caller may use `flush(signal)` with an AbortSignal; cancellation relies on the transport honoring it. Observed Retry-After deadlines are persisted before receipt lookup and cleared by `clearQueue()`; a storage failure stops the flush. The elapsed retry budget does not include time waiting for the storage lock. No automatic retries are enabled by default.

## محدودیت اختیاری صف و تلاش مجدد

گزینه‌های `maxQueueBytes` (اندازه UTF-8 آرایه JSON رویدادها، بدون سربار ذخیره‌سازی) و `maxEventAgeMs` حجم و عمر داده محلی را محدود می‌کنند. رویداد جدید بیش از حد بزرگ بدون حذف سایر رویدادها کنار گذاشته می‌شود. تعداد حذف‌ها در اطلاعات تشخیصی ثبت می‌شود. انقضا هنگام افزودن، تخلیه یا بررسی صف اعمال می‌شود و زمان‌سنج پس‌زمینه ندارد. نسخه‌های پشتیبان پاک نمی‌شوند.

در حالت `receiptAwareFlush: true`، گزینه `receiptRetry` تلاش مجدد نمایی با تأخیر تصادفی، سقف تعداد و زمان را فعال می‌کند. مهلت Retry-After پس از بازکردن مجدد همان صف نیز رعایت می‌شود و در صورت تعویق، خطای `ReceiptRetryDeferredError` شامل `notBefore` است. برای لغو می‌توان از `flush(signal)` استفاده کرد؛ انتقال شبکه باید لغو را پشتیبانی کند. مهلت Retry-After پیش از بررسی رسید ذخیره و با `clearQueue()` پاک می‌شود؛ خطای ذخیره‌سازی تخلیه را متوقف می‌کند. بودجه زمانی تلاش مجدد، انتظار قفل ذخیره‌سازی را شامل نمی‌شود. تلاش مجدد خودکار به صورت پیش‌فرض فعال نیست.

### Credentialed redirects

Session, admission and receipt requests use Fetch's `redirect: "manual"` policy and treat redirect responses as failures, retaining unresolved queued events. Configure the final HTTPS API URL directly. Custom fetch implementations must honor this policy; React Native networking implementations may not support it consistently, so use a trusted transport that rejects redirects and verify it on the target platform. These tests verify the requested policy and handling, not native network enforcement.

### تغییر مسیر درخواست‌های احراز هویت‌شده

درخواست نشست، پذیرش و رسید از سیاست `redirect: "manual"` استفاده می‌کنند و پاسخ تغییر مسیر را خطا می‌دانند؛ داده تأییدنشده در صف باقی می‌ماند. نشانی نهایی HTTPS را مستقیم تنظیم کنید. انتقال سفارشی باید سیاست را رعایت کند؛ پیاده‌سازی شبکه React Native ممکن است آن را به‌طور کامل پشتیبانی نکند، بنابراین انتقال معتبر با رد تغییر مسیر را روی دستگاه هدف بررسی کنید. آزمون‌ها سیاست درخواست و پردازش پاسخ را می‌سنجند، نه اجرای شبکه بومی.


### Automatic queue replay

Call `const stop = client.startAutoReplay(5000, console.error)` when the app is active. It attempts immediate delivery and retries periodically. Call `stop()` on unmount or when leaving the foreground; enable `receiptAwareFlush: true` for cancellation-aware selective reconciliation. Legacy in-flight requests may finish. Manual and automatic flushes share the existing queue lock. The app must manage its own foreground lifecycle; JavaScript timers do not guarantee execution while suspended. Use one client per storage key.

Numeric Retry-After delta seconds are capped at 24 hours, matching the other durable SDKs; future HTTP-date values remain absolute deadlines. The cap prevents malformed oversized numeric hints from disabling replay indefinitely.

مقدار عددی Retry-After بر حسب ثانیه مانند سایر SDKهای پایدار حداکثر ۲۴ ساعت است؛ تاریخ HTTP آینده همچنان مهلت مطلق است. این سقف از تعویق نامحدود بازپخش با مقدار عددی غیرعادی جلوگیری می‌کند.

Both legacy and receipt-aware modes freeze JSON payloads and dimensions before asynchronous queue work. Failed legacy admissions retain their original event identities and ordering under the existing queue lock and eviction limits.

در هر دو حالت قدیمی و بررسی رسید، داده و ابعاد JSON پیش از کار ناهمگام صف ثابت می‌شوند. پذیرش ناموفق قدیمی شناسه و ترتیب اصلی را با رعایت قفل و محدودیت حذف صف حفظ می‌کند.

Set `collectDeviceInfo: false` to omit client runtime metadata for newly created sessions in either delivery mode. The default remains `{"runtime":"react-native"}`. This does not modify cached sessions, manually supplied event content or server-side IP/User-Agent policies.

برای نشست جدید، گزینهٔ `collectDeviceInfo: false` فرادادهٔ محیط اجرای کلاینت را در هر دو حالت حذف می‌کند. پیش‌فرض `{"runtime":"react-native"}` حفظ می‌شود. نشست ذخیره‌شده، رویداد دستی و سیاست IP و User-Agent سرور تغییر نمی‌کنند.
