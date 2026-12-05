# Durable browser queue (opt-in)

```ts
import { DurableEyeClient } from "./src/index";

const eye = new DurableEyeClient({
  endpoint: "https://eye.example",
  tenantId: "tenant-id",
  apiKey: "client-key",
  queueKey: "consented-events",
  maxBufferSize: 1000,
  maxQueueBytes: 1024 * 1024,
  maxEventAgeMs: 7 * 86400000,
  receiptMaxAttempts: 2,
});
await eye.ensureSession();
await eye.track("purchase", { currency: "EUR" }, { amount: 10 });
const stop = eye.startAutoReplay(5000, error => console.warn(error));
// On teardown: stop();
// For manual replay: await eye.flush();
// To clear: stop(); await eye.clearQueue();
```

This is a separate asynchronous SDK entry point, not the synchronous CDN auto-tracking client. Existing tracking defaults remain unchanged. IndexedDB and Web Locks are required; unsupported or failed storage rejects operations rather than silently falling back to RAM. Await track to confirm local transaction completion; this does not guarantee delivery or survival of browser eviction, site data clearing, private-mode restrictions or physical disk failure.

Queue identity includes normalized API endpoint, tenant and queue key in the current origin/storage partition. It never includes the API key. Multiple instances/tabs using the same scope serialize operations through Web Locks. No cross-origin synchronization or secret storage is provided. A new session does not relabel old events. Replay after page/process restart uses the committed queue with the same scope and original IDs. Auto replay is explicit and attempts startup, online and periodic flushes. No background service-worker or unload guarantee is provided.

Count, serialized UTF-8 event-array bytes (excluding database overhead) and age are bounded; oldest events may be evicted and counted. Individually oversized new events are dropped without evicting others. Expiry is enforced on track, diagnostics and flush (including between chunks), not by a storage timer. Each chunk has at most 100 events of one session and uses the existing receipt reconciliation protocol. Confirmed events are removed transactionally before advancing, unconfirmed events remain for retry, and observed Retry-After deadlines are persisted with reconciliation. Receipt membership is not proof of materialization or payload equality. A crash before reconciliation may replay an already-admitted ID.

Stop automatic replay before clearing local data. `clearQueue()` deletes only the selected local record, including cached session and diagnostics; it does not erase server data, browser backups or filesystem remnants. Do not track sensitive data without appropriate authorization and consent.

## فارسی

کلاینت ناهمگام `DurableEyeClient` به‌صورت اختیاری از IndexedDB و Web Locks استفاده می‌کند و رفتار SDK همگام و CDN را تغییر نمی‌دهد. پس از فراخوانی `await eye.track(...)` تراکنش محلی ثبت شده است، اما این به معنای تضمین تحویل یا بقای داده در برابر حذف مرورگر نیست. در صورت عدم پشتیبانی یا خطای ذخیره‌سازی، عملیات با خطا متوقف می‌شود.

صف بر اساس endpoint، تنانت و `queueKey` در محدوده ذخیره‌سازی همان مرورگر جدا می‌شود و کلید API در آن ذخیره نمی‌شود. نمونه‌ها و تب‌های هم‌محدوده با Web Locks هماهنگ می‌شوند. پس از راه‌اندازی مجدد، رویدادها با شناسه و نشست اولیه بازپخش می‌شوند. `startAutoReplay` به صورت اختیاری تلاش در شروع، اتصال مجدد و فواصل زمانی را فعال می‌کند؛ سرویس پس‌زمینه یا تضمین ارسال هنگام خروج وجود ندارد.

سقف تعداد، اندازه UTF-8 آرایه رویدادها (بدون سربار پایگاه داده) و عمر داده قابل تنظیم است؛ قدیمی‌ترین رویدادها ممکن است حذف شوند و شمار حذف‌ها ثبت می‌شود. رویداد بیش از حد بزرگ سایر رویدادها را حذف نمی‌کند. انقضا هنگام افزودن، بررسی یا تخلیه صف اعمال می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد؛ فقط رویدادهای تأییدشده با تراکنش حذف می‌شوند و بقیه برای تلاش بعدی باقی می‌مانند. مهلت Retry-After مشاهده‌شده همراه نتیجه ذخیره می‌شود. رسید تضمین ثبت نهایی یا برابری محتوا نیست.

پیش از `clearQueue()` بازپخش خودکار را متوقف کنید. این عملیات فقط صف، نشست و اطلاعات تشخیصی محلی همان محدوده را حذف می‌کند؛ داده سرور، نسخه پشتیبان و بقایای فایل را حذف نمی‌کند. بدون مجوز و رضایت لازم داده حساس جمع‌آوری نکنید.

Only one automatic replay loop may be active per client. Stop it before restarting; stale teardown cannot stop a newer loop. Manual and scheduled operations use the same origin-wide queue lock.

در هر کلاینت فقط یک حلقهٔ بازپخش خودکار فعال است. پیش از آغاز مجدد آن را متوقف کنید. توقف حلقهٔ قبلی روی حلقهٔ جدید اثری ندارد. عملیات دستی و زمان‌بندی‌شده از قفل مشترک صف استفاده می‌کنند.
