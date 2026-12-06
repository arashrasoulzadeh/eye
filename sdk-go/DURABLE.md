# Go durable queue

Use a separate private, existing directory and one active process per queue path. This optional client keeps the original in-memory client unchanged.

```go
c, err := eyesdk.NewDurableClient(eyesdk.DurableOptions{
    Endpoint: "https://eye.example",
    APIKey: key,
    TenantID: tenant,
    QueuePath: "/private/eye-queue.json",
    MaxBufferSize: 1000,
    MaxQueueBytes: 1 << 20,
    MaxEventAge: 7 * 24 * time.Hour,
    ReceiptMaxAttempts: 2,
})
if err != nil { return err }
defer c.Close()
if _, err := c.EnsureSession(ctx); err != nil { return err }
if err := c.Track("purchase", map[string]any{"amount": 10}, nil); err != nil { return err }
confirmed, err := c.Flush(ctx)
```

The queue is bound to the endpoint and tenant, never the API key. Session and original event identities survive reopening. Track snapshots JSON payloads and dimensions, preserving JSON numbers. It commits by syncing a private temporary file and renaming it before reporting success. This is not a physical disk failure or directory-fsync guarantee; the caller must protect the directory and provide exclusive cross-process ownership. Same-process duplicate paths are rejected. Operations serialize within a client; Track and Diagnostics can wait behind a flush. Use a cancellable context for Flush and EnsureSession. No automatic replay goroutine is started; call Flush on restart/reconnect or schedule it in the application.

Count, serialized event-array bytes (excluding metadata) and age limits default to 1000, 1 MiB and seven days. Oversized new events are counted as drops without evicting others. Expiry occurs during queue operations, not via a timer. The client persists each receipt reconciliation, including observed Retry-After deadlines, and returns the confirmed count even on partial failure. Unconfirmed events remain for later attempts, subject to quota/expiry. Receipt membership is not proof of materialization or payload equality. A crash before reconciliation may replay an already-admitted ID.

`ClearQueue()` clears local events, cached session and diagnostics while retaining ownership. `Close()` releases the in-process reservation and does not erase the file. Neither operation erases server-side data, filesystem remnants or backups. Storage is not encrypted.

## فارسی

کلاینت اختیاری `NewDurableClient` از فایل محلی استفاده می‌کند و رفتار کلاینت حافظه‌ای را تغییر نمی‌دهد. برای هر صف مسیر خصوصی جداگانه در پوشه موجود و تنها یک فرایند فعال تعیین کنید. صف به endpoint و تنانت متصل است و کلید API در آن ذخیره نمی‌شود. نشست و شناسه رویدادها پس از بازکردن مجدد حفظ می‌شوند. داده JSON هنگام افزودن مستقل از تغییرات بعدی فراخواننده ثبت می‌شود. فایل موقت خصوصی همگام و سپس جایگزین می‌شود؛ تضمین خرابی دیسک یا fsync پوشه و قفل میان فرایندها وجود ندارد. مسیر تکراری در همان فرایند رد می‌شود. برای تخلیه و ایجاد نشست از context قابل لغو استفاده کنید. بازپخش خودکار پس‌زمینه وجود ندارد و برنامه باید پس از راه‌اندازی یا اتصال مجدد `Flush` را فراخوانی کند.

حد پیش‌فرض تعداد، حجم آرایه JSON (بدون سربار) و عمر صف به‌ترتیب ۱۰۰۰، ۱ مگابایت دودویی و هفت روز است. رویداد بیش از حد بزرگ بدون حذف سایر رویدادها کنار گذاشته می‌شود و شمار حذف‌ها ثبت می‌شود. انقضا در عملیات صف اعمال می‌شود. فقط رویدادهای تأییدشده حذف می‌شوند و مهلت Retry-After مشاهده‌شده همراه نتیجه ثبت می‌شود. در خطای جزئی، تعداد رویدادهای تأییدشده نیز بازگردانده می‌شود. رسید تضمین ثبت نهایی یا برابری محتوا نیست.

`ClearQueue()` داده صف، نشست و اطلاعات تشخیصی محلی را با حفظ مالکیت حذف می‌کند. `Close()` فقط رزرو مسیر در فرایند را آزاد می‌کند. هیچ‌یک داده سرور، نسخه پشتیبان یا بقایای فایل را حذف نمی‌کنند. فایل رمزنگاری نشده است.


The durable client also rejects HTTP redirects; configure the final API URL directly. Redirect failures retain unconfirmed events under the normal queue limits.

کلاینت پایدار نیز تغییر مسیر HTTP را رد می‌کند؛ نشانی نهایی API را مستقیم تنظیم کنید. رویداد تأییدنشده طبق محدودیت صف باقی می‌ماند.


### Automatic replay

Call `done, err := client.StartAutoReplay(ctx, 5*time.Second, onError)` to attempt delivery immediately and retry periodically. Cancel the supplied context and wait for `done` before shutting down the client. Only one replay loop per client is allowed. Callbacks run on the replay goroutine and must return promptly. The existing queue lock serializes manual and automatic flushes. Close cancels replay after obtaining the queue lock; cancel the context first to interrupt active HTTP requests. Separate processes still require separate queue paths.

### In-memory delivery coordination

Both in-memory delivery modes snapshot JSON payloads and dimensions at Track time. Invalid JSON returns an error before buffering; PeekBuffer returns independent copies with JSON numbers represented as json.Number. Manual, timer and size-triggered flushes share one admission reservation. Overlapping manual legacy flushes return ErrFlushInProgress; receipt-aware callers retain ErrReceiptFlushInProgress. Failed legacy batches return ahead of new arrivals, subject to the existing ring-buffer eviction policy. Legacy whole-batch acknowledgement remains unchanged.

در هر دو حالت حافظه‌ای، داده و ابعاد JSON هنگام Track ثابت می‌شوند. JSON نامعتبر پیش از ورود به بافر خطا می‌دهد و PeekBuffer نسخهٔ مستقل با اعداد json.Number بازمی‌گرداند. تخلیهٔ دستی، زمان‌بندی‌شده و مبتنی بر اندازه یک رزرو مشترک دارند. تخلیهٔ هم‌زمان قدیمی با ErrFlushInProgress و حالت رسید با ErrReceiptFlushInProgress رد می‌شود. دستهٔ ناموفق قدیمی پیش از رویدادهای جدید بازمی‌گردد، با رعایت سیاست حذف بافر حلقوی. تأیید کل دسته در حالت قدیمی تغییر نکرده است.

Device metadata: `DurableOptions.DisableDeviceInfo` omits all client-supplied platform metadata for newly created sessions. `IncludeHostname` is an explicit opt-in; OS and architecture remain default unless disabled. This does not change existing sessions or server-side IP/user-agent collection.

فرادادهٔ دستگاه: `DurableOptions.DisableDeviceInfo` همهٔ فرادادهٔ دستگاه کلاینت را در نشست جدید حذف می‌کند. `IncludeHostname` به‌صورت اختیاری نام میزبان را فعال می‌کند؛ سیستم‌عامل و معماری به‌طور پیش‌فرض ارسال می‌شوند مگر اینکه غیرفعال شوند. نشست‌های قبلی و جمع‌آوری IP و User-Agent سمت سرور تغییر نمی‌کنند.
