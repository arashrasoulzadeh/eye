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

The default remains legacy flush behavior. Receipt-aware mode sends at most 100 events from one session per request, checks exact acceptance counts, and looks up receipts when admission is partial or ambiguous. Only confirmed IDs are removed, with each reconciliation persisted before processing the next chunk. Unconfirmed events remain for later flushes or process restart; the caller must schedule retries. Requests share a ten-second per-chunk abort budget. There is no automatic backoff, end-to-end delivery guarantee or proof of materialization.

Use a separate private queue file for each endpoint and tenant, with one active client/writer. New files are bound to their endpoint and tenant, not the API key. Unbound nonempty legacy queues must be drained using their original configuration or cleared before opting in. File replacement is atomic but not an fsync guarantee. Queue count limits can evict oldest events; byte/age limits and encryption are not implemented.

`await eye.clearQueue()` clears local queued data, cached session and diagnostics while retaining ownership. This does not erase server data, backups or filesystem remnants.

## فارسی

فایل‌های تولیدی `dist/` دیگر در مخزن نگهداری نمی‌شوند. `npm ci` مرحله ساخت prepare را اجرا می‌کند و `npm pack` بسته اجرایی و تعریف نوع را بدون فایل‌های آزمون می‌سازد. برای استفاده مستقیم از مخزن `npm ci && npm run build` را اجرا کنید. حالت بررسی رسید با گزینه `receiptAwareFlush: true` فعال می‌شود و رفتار پیش‌فرض تغییر نمی‌کند. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد؛ در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و داده‌های باقی‌مانده حتی پس از راه‌اندازی مجدد قابل ارسال‌اند. زمان‌بندی تلاش مجدد بر عهده فراخواننده است. مهلت لغو هر دسته ده ثانیه است و تضمین تحویل یا ثبت نهایی وجود ندارد.

برای هر تنانت و endpoint فایل خصوصی جداگانه با یک نویسنده فعال استفاده کنید. فایل جدید به تنانت و endpoint متصل است نه کلید API؛ صف قدیمی بدون مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا پاک شود. جایگزینی فایل اتمیک است اما تضمین fsync نیست. محدودیت تعداد صف ممکن است قدیمی‌ترین داده را حذف کند؛ محدودیت بایت و سن و رمزنگاری اضافه نشده‌اند.

`await eye.clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را پاک می‌کند و مالکیت را حفظ می‌کند. این عملیات داده سرور، نسخه پشتیبان یا بقایای فایل را حذف نمی‌کند.
