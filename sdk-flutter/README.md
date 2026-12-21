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
final player = await eye.resolvePlayer();
await eye.track('purchase', payload: {'amount': 10});
await eye.flush();
final standings = await eye.leaderboard('game', playerKey: player.key);
print(standings.me?.score);
```

## Player identity and leaderboards

Call `resolvePlayer()` after creating the current session and before tracking events. Store the returned `player.key` in the application's private credential store; the SDK does not write bearer credentials into the analytics queue file. Pass that key to `leaderboard()` to receive the top rows and the player's `me` row, including a null rank and zero score before the player has a matching contribution.

For a provider sign-in such as Bazaar, have a trusted tenant backend verify the provider account and mint a short-lived, single-use `identity_token` with `POST /admin/leaderboards/ticket`. Pass the token to `resolvePlayer(identityToken: token)` for a new identity, or pass both the saved guest key and token to link the guest with `resolvePlayer(playerKey: guestKey, identityToken: token)`. Save the returned player key, which can change after an account merge. Do not send raw provider account IDs to Eye.

`flush()` confirms event admission, not leaderboard calculation. Active leaderboard snapshots refresh asynchronously on the server, so reload standings after the worker has processed the accepted event. Rules must match the exact event name and any configured dimension filters.

Receipt-aware delivery is opt-in. The SDK sends up to 100 events from one session, verifies exact acceptance or queries receipt membership after ambiguous/partial admission, and persists removal of only confirmed IDs. Errors leave unresolved events in local storage for a later caller-controlled retry, including across restart. The default HTTP adapter bounds receipt response bodies; custom adapters may buffer bodies before validation. There is no automatic retry budget or cancellation contract for arbitrary transports.

Use a separate private queue file for each endpoint and tenant, with one active writer. Newly created queues are bound to endpoint and tenant, not the API key. Unbound nonempty legacy data must be drained using its original configuration or cleared before opting in. `await eye.clearQueue()` deletes local queued events, cached session and diagnostics, retaining ownership. This does not erase server data, backups or filesystem remnants. The count cap and optional byte/age limits may evict events. Encryption, power-loss guarantees and multi-process locks are not provided. Receipt membership is not proof of materialization.

## فارسی

### شروع و بررسی اتصال

با `EyeClient` طبق نمونه بالا، نشانی HTTPS، کلید کلاینت تنانت توسعه و مسیر خصوصی صف را تنظیم کنید. سپس:

```dart
final sessionId = await eye.ensureSession();
await eye.track('setup_check', payload: {});
await eye.flush();
```
شناسه `sessionId` و نام `setup_check` را در ابزار عیب‌یابی همان تنانت وارد کنید. اگر طرح داده نام دیگری را لازم می‌داند، نام مجاز را در هر دو محل استفاده کنید. از کلید مدیر استفاده نکنید و هیچ کلیدی را در فرم عیب‌یابی وارد نکنید.

در این بررسی فقط مشاهده یک رویداد خام ذخیره‌شده تأیید می‌شود؛ نبود مشاهده ممکن است به علت صف، ساعت دستگاه یا سیاست طرح داده باشد و موفقیت یک رویداد تضمین تحویل همه رویدادها نیست.

### رفتار تحویل و صف

حالت بررسی رسید با گزینه `receiptAwareFlush: true` فعال می‌شود. در پذیرش ناقص یا مبهم فقط شناسه‌های تأییدشده حذف می‌شوند و شناسه و محتوای سایر رویدادها برای تلاش بعدی حتی پس از راه‌اندازی مجدد حفظ می‌شود. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد. فراخواننده زمان تلاش بعدی را تعیین می‌کند؛ تأخیر خودکار و قرارداد لغو برای همه انتقال‌ها وجود ندارد.

برای هر تنانت و endpoint فایل خصوصی جداگانه با یک نویسنده استفاده کنید. صف جدید مالکیت را ثبت می‌کند و کلید API را ذخیره نمی‌کند. صف قدیمی بدون مالکیت باید ابتدا با تنظیمات اصلی تخلیه یا پاک شود. `clearQueue()` صف، نشست و اطلاعات تشخیصی محلی را پاک می‌کند و مالکیت را تغییر نمی‌دهد. محدودیت اختیاری بایت و سن در بخش بعد توضیح داده شده است؛ تضمین تحویل، حذف نسخه پشتیبان و رمزنگاری وجود ندارد.

## Optional durable queue bounds

Set `maxQueueBytes` (serialized UTF-8 event-array bytes, not file-system overhead) and `maxEventAgeMs` to limit retained events. Both are optional and the existing count-only defaults remain unchanged. Oversized new events are dropped without evicting existing fitting events. Expiry is enforced on track, diagnostics and flush (including between receipt chunks), not by a background timer.

In receipt-aware mode the default HTTP transport exposes Retry-After and the client persists observed transient deadlines (delta seconds capped at 24 hours or HTTP-date). Reconciliation of the current admission may still proceed; later admissions reject with `ReceiptRetryDeferredError` and `notBeforeMs` until the deadline, including after reopening the queue. Custom transports must supply the optional `EyeResponse.retryAfter` field to enable this handling. The application schedules restart/reconnect replay and retries. The one-active-writer requirement remains; no physical disk quota, secure deletion, directory-fsync, automatic backoff or total request deadline is guaranteed.

## محدودیت اختیاری صف پایدار

گزینه‌های `maxQueueBytes` (اندازه UTF-8 آرایه JSON رویدادها، بدون سربار فایل) و `maxEventAgeMs` سقف اختیاری حجم و عمر هستند؛ پیش‌فرض محدودیت تعداد قبلی حفظ می‌شود. رویداد جدید بیش از حد بزرگ بدون حذف رویدادهای موجود کنار گذاشته می‌شود و شمار حذف‌ها ثبت می‌شود. انقضا هنگام افزودن، بررسی و تخلیه صف، از جمله بین دسته‌ها، اعمال می‌شود و زمان‌سنج پس‌زمینه ندارد.

در حالت بررسی رسید، مهلت Retry-After مشاهده‌شده ثبت می‌شود (ثانیه با سقف ۲۴ ساعت یا تاریخ HTTP). بررسی رسید پذیرش فعلی می‌تواند ادامه یابد؛ پذیرش بعدی حتی پس از بازکردن مجدد تا مهلت ثبت‌شده به تعویق می‌افتد و خطای `ReceiptRetryDeferredError` شامل `notBeforeMs` است. انتقال سفارشی باید فیلد اختیاری `EyeResponse.retryAfter` را فراهم کند. برنامه بازپخش پس از راه‌اندازی یا اتصال مجدد و تلاش دوباره را زمان‌بندی می‌کند. هر فایل صف تنها یک نویسنده فعال دارد و تضمین حجم دیسک، پاک‌سازی امن، fsync پوشه، تأخیر خودکار یا مهلت کلی درخواست وجود ندارد.

### HTTP redirects

The built-in HTTP transport rejects redirects for credentialed session, admission and receipt requests. Configure the final HTTPS API URL directly. A redirect is an error and does not remove unconfirmed events. Custom transports must enforce the same policy. Loopback JVM/Dart tests verify the transport policy; native-device network behavior still requires verification.

### تغییر مسیر HTTP

انتقال HTTP داخلی تغییر مسیر درخواست‌های نشست، پذیرش و رسید را رد می‌کند. نشانی نهایی HTTPS را مستقیم تنظیم کنید. تغییر مسیر خطا محسوب می‌شود و رویداد تأییدنشده را حذف نمی‌کند. انتقال سفارشی نیز باید همین سیاست را اجرا کند. آزمون‌های محلی JVM و Dart سیاست انتقال را بررسی می‌کنند؛ رفتار شبکه دستگاه واقعی هنوز نیازمند بررسی است.


### Automatic replay

Call `final stop = client.startAutoReplay(interval: const Duration(seconds: 5));` to attempt delivery immediately and retry periodically. Set `receiptAwareFlush: true` for selective receipt reconciliation. Call `stop()` when disposing the owning widget or leaving the foreground. An active flush may finish after teardown. Manual and automatic delivery share the existing queue lock. The app owns lifecycle integration; timers do not guarantee delivery while suspended. Use one client per queue path.

Both legacy and receipt-aware delivery snapshot JSON payloads and dimensions before the first asynchronous queue operation. Invalid JSON fails Track before queue mutation. Manual and automatic flushes share one queue lock, so failed legacy batches retain their original identities and order, subject to existing eviction limits.

در هر دو حالت قدیمی و بررسی رسید، داده و ابعاد JSON پیش از نخستین عملیات ناهمگام صف ثابت می‌شوند. JSON نامعتبر پیش از تغییر صف خطا می‌دهد. تخلیهٔ دستی و خودکار قفل مشترک دارند و دستهٔ ناموفق قدیمی شناسه و ترتیب اولیه را با رعایت محدودیت حذف حفظ می‌کند.

Set `collectDeviceInfo: false` to omit client runtime metadata for newly created sessions in either delivery mode. The default remains `{"runtime":"flutter"}`. Existing sessions, manual event content, and server-side IP/User-Agent policies are unaffected.

برای نشست جدید، گزینهٔ `collectDeviceInfo: false` فرادادهٔ محیط اجرای کلاینت را در هر دو حالت حذف می‌کند. پیش‌فرض `{"runtime":"flutter"}` حفظ می‌شود. نشست قبلی، رویداد دستی و سیاست IP و User-Agent سرور تغییر نمی‌کنند.
