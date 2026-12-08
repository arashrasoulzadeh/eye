# Eye Node SDK

Generated `dist/` files are no longer checked in. `npm ci` runs the prepare build, and `npm pack` builds a clean installable package containing only the runtime and declaration outputs. For a source checkout, use `npm ci && npm run build` before importing. Enable receipt-aware replay when the Eye API server supports `POST /ingest/receipts`:

```ts
import { EyeNodeClient } from "eye-node-sdk";
const eye = new EyeNodeClient({
  endpoint: "https://eye.example",
  tenantId: "tenant-id",
  apiKey: process.env.EYE_API_KEY!,
  queueFile: "private/eye-queue.json",
  receiptAwareFlush: true,
});
await eye.ensureSession();
await eye.track("purchase", { amount: 10 });
await eye.flush();
```

The default remains legacy flush behavior. Receipt-aware mode sends at most 100 events from one session per request, checks exact acceptance counts, and looks up receipts when admission is partial or ambiguous. Only confirmed IDs are removed, with each reconciliation persisted before processing the next chunk. Unconfirmed events remain for later flushes or process restart; the caller can schedule retries or opt into `startAutoReplay`. Requests share a ten-second per-chunk abort budget. There is no automatic backoff, end-to-end delivery guarantee or proof of materialization.

Use a separate private queue file for each endpoint and tenant, with one active client/writer. New files are bound to their endpoint and tenant, not the API key. Unbound nonempty legacy queues must be drained using their original configuration or cleared before opting in. File replacement is atomic but not an fsync guarantee. Count limits and optional byte/age limits can evict oldest events. Storage encryption is not implemented.

`await eye.clearQueue()` clears local queued data, cached session and diagnostics while retaining ownership. This does not erase server data, backups or filesystem remnants.

## فارسی

### شروع و بررسی اتصال

برای شروع، در پوشه SDK دستور `npm ci && npm run build` را اجرا کنید. پس از ساخت `EyeNodeClient` طبق نمونه بالا، با کلید کلاینت تنانت توسعه، این مراحل را انجام دهید:

```ts
const sessionId = await eye.ensureSession();
await eye.track("setup_check", {});
await eye.flush();
```
شناسه `sessionId` و نام رویداد `setup_check` را در ابزار عیب‌یابی همان تنانت وارد کنید. اگر سیاست طرح داده نام دیگری می‌خواهد، از نام مجاز یکسان در هر دو محل استفاده کنید. کلید API را از محیط امن برنامه بخوانید، نه از کد یا فرم عیب‌یابی.

در این بررسی فقط مشاهده یک رویداد خام ذخیره‌شده تأیید می‌شود؛ نبود مشاهده ممکن است به علت صف، ساعت دستگاه یا سیاست طرح داده باشد و موفقیت یک رویداد تضمین تحویل همه رویدادها نیست.

### رفتار تحویل و صف

فایل‌های تولیدی `dist/` دیگر در مخزن نگهداری نمی‌شوند. `npm ci` مرحله ساخت prepare را اجرا می‌کند و `npm pack` بسته اجرایی و تعریف نوع را بدون فایل‌های آزمون می‌سازد. برای استفاده مستقیم از مخزن `npm ci && npm run build` را اجرا کنید. حالت بررسی رسید با گزینه `receiptAwareFlush: true` فعال می‌شود و رفتار پیش‌فرض تغییر نمی‌کند. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد؛ در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و داده‌های باقی‌مانده حتی پس از راه‌اندازی مجدد قابل ارسال‌اند. فراخواننده می‌تواند تلاش مجدد را زمان‌بندی کند یا `startAutoReplay` را فعال کند. مهلت لغو هر دسته ده ثانیه است و تضمین تحویل یا ثبت نهایی وجود ندارد.

برای هر تنانت و endpoint فایل خصوصی جداگانه با یک نویسنده فعال استفاده کنید. فایل جدید به تنانت و endpoint متصل است نه کلید API؛ صف قدیمی بدون مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا پاک شود. جایگزینی فایل اتمیک است اما تضمین fsync نیست. محدودیت تعداد صف ممکن است قدیمی‌ترین داده را حذف کند؛ محدودیت بایت و سن و رمزنگاری اضافه نشده‌اند.

`await eye.clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را پاک می‌کند و مالکیت را حفظ می‌کند. این عملیات داده سرور، نسخه پشتیبان یا بقایای فایل را حذف نمی‌کند.

## Optional durable queue limits and backpressure

Set `maxQueueBytes` to cap the serialized UTF-8 event-array size (excluding queue metadata and file-system overhead), and `maxEventAgeMs` to expire old events. Both are optional; existing count-only defaults remain unchanged. Oversized new events are counted as drops without evicting existing fitting events. Expiry is enforced on track, diagnostics and flush, including between receipt chunks, not by a background timer.

Receipt-aware mode records observed transient Retry-After deadlines (delta seconds capped at 24 hours or HTTP-date). Receipt reconciliation can still proceed for the current admission. Future admissions respect the persisted deadline, even after reopening, and reject with `ReceiptRetryDeferredError` containing `notBefore` (epoch milliseconds). The caller schedules later retries. The queue still requires one active writer per file; these limits are not a physical disk quota, secure deletion, or power-loss guarantee.

## محدودیت اختیاری صف و فشار برگشتی

گزینه‌های `maxQueueBytes` (اندازه UTF-8 آرایه JSON رویدادها، بدون سربار فایل) و `maxEventAgeMs` سقف اختیاری حجم و عمر هستند. پیش‌فرض محدودیت تعداد قبلی حفظ می‌شود. رویداد جدید بیش از حد بزرگ بدون حذف رویدادهای موجود کنار گذاشته می‌شود و شمار حذف‌ها ثبت می‌شود. انقضا هنگام افزودن، بررسی و تخلیه صف اعمال می‌شود، نه با زمان‌سنج پس‌زمینه.

در حالت بررسی رسید، مهلت Retry-After مشاهده‌شده ثبت می‌شود (ثانیه با سقف ۲۴ ساعت یا تاریخ HTTP). بررسی رسید پذیرش فعلی می‌تواند ادامه یابد. پذیرش بعدی حتی پس از بازکردن مجدد تا مهلت ثبت‌شده به تعویق می‌افتد و خطای `ReceiptRetryDeferredError` شامل `notBefore` بر حسب میلی‌ثانیه است. زمان‌بندی تلاش مجدد بر عهده برنامه است. هر فایل صف همچنان تنها یک نویسنده فعال دارد و این محدودیت‌ها تضمین حجم دیسک، پاک‌سازی امن یا قطع برق نیستند.

### Credentialed redirects

Session, admission and receipt requests use Fetch's `redirect: "manual"` policy and treat redirect responses as failures, retaining unresolved queued events. Configure the final HTTPS API URL directly. Custom fetch implementations must honor this policy; React Native networking implementations may not support it consistently, so use a trusted transport that rejects redirects and verify it on the target platform. These tests verify the requested policy and handling, not native network enforcement.

### تغییر مسیر درخواست‌های احراز هویت‌شده

درخواست نشست، پذیرش و رسید از سیاست `redirect: "manual"` استفاده می‌کنند و پاسخ تغییر مسیر را خطا می‌دانند؛ داده تأییدنشده در صف باقی می‌ماند. نشانی نهایی HTTPS را مستقیم تنظیم کنید. انتقال سفارشی باید سیاست را رعایت کند؛ پیاده‌سازی شبکه React Native ممکن است آن را به‌طور کامل پشتیبانی نکند، بنابراین انتقال معتبر با رد تغییر مسیر را روی دستگاه هدف بررسی کنید. آزمون‌ها سیاست درخواست و پردازش پاسخ را می‌سنجند، نه اجرای شبکه بومی.


### Automatic durable queue replay

Call `const stop = client.startAutoReplay(5000, error => console.error(error));` to replay persisted events immediately and retry periodically. Use `receiptAwareFlush: true` for receipt-aware reconciliation. Call `stop()` during shutdown; an active flush may finish. The timer does not keep Node running by itself. Use one client per queue file; replay does not create sessions or provide cross-process locking.

Only one automatic replay loop may be active per client. Stop it before restarting; repeated teardown of an older loop cannot stop a newer loop. In-flight manual and scheduled flushes share the queue lock.

در هر کلاینت فقط یک حلقهٔ بازپخش خودکار فعال است. پیش از آغاز مجدد آن را متوقف کنید. توقف دوبارهٔ حلقهٔ قبلی روی حلقهٔ جدید اثری ندارد. تخلیهٔ دستی و خودکار از قفل مشترک صف استفاده می‌کنند.

Both legacy and receipt-aware modes freeze JSON payloads and dimensions before asynchronous queue work. Failed legacy admissions retain their original event identities and ordering under the existing queue lock and eviction limits.

در هر دو حالت قدیمی و بررسی رسید، داده و ابعاد JSON پیش از کار ناهمگام صف ثابت می‌شوند. پذیرش ناموفق قدیمی شناسه و ترتیب اصلی را با رعایت قفل و محدودیت حذف صف حفظ می‌کند.

Set `collectDeviceInfo: false` to omit client runtime metadata for newly created sessions in either delivery mode. The default remains `{"runtime":"node"}`. This does not modify cached sessions, manually supplied event content or server-side IP/User-Agent policies.

برای نشست جدید، گزینهٔ `collectDeviceInfo: false` فرادادهٔ محیط اجرای کلاینت را در هر دو حالت حذف می‌کند. پیش‌فرض `{"runtime":"node"}` حفظ می‌شود. نشست ذخیره‌شده، رویداد دستی و سیاست IP و User-Agent سرور تغییر نمی‌کنند.

Receipt reconciliation never deletes events on the basis of a response returned after the chunk abort budget, even if a custom fetch ignores its abort signal. Such a transport must still settle its promises; the SDK cannot force it to release network resources. Observed Retry-After hints are retained.

اگر fetch سفارشی سیگنال لغو را نادیده بگیرد، پاسخ پس از مهلت دسته باعث حذف رویدادها نمی‌شود. چنین انتقالی باید promise خود را پایان دهد؛ SDK نمی‌تواند آزادسازی منابع شبکه را اجبار کند. مهلت Retry-After مشاهده‌شده حفظ می‌شود.
