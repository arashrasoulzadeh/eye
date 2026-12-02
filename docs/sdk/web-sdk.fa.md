# SDK وب

کلاینت TypeScript برای ثبت رویداد در مرورگر، ذخیره نشست و ارسال دسته‌ای داده‌ها.

```bash
cd web-sdk
npm install
npm run build:cdn
```

```typescript
import { EyeClient } from 'eye-sdk';
const eye = new EyeClient({
  tenantId: 'my-tenant',
  endpoint: 'https://api.example.com',
  apiKey: 'tenant-api-key'
});
await eye.ensureSession('https://api.example.com', 'tenant-api-key');
eye.track('page_view', { page: '/pricing' });
eye.identify('user-123', { plan: 'pro' });
await eye.flush();
eye.destroy();
```

## متدها

| متد | کاربرد |
|---|---|
| `ensureSession` | ایجاد یا بازیابی نشست |
| `getSessionId` | شناسه نشست |
| `track` | ثبت رویداد در صف |
| `identify` | افزودن هویت به رویدادهای بعدی |
| `flush` | ارسال داده‌های صف |
| `destroy` | توقف زمان‌بند |
| `BufferLen` | تعداد رویدادهای صف |
| `PeekBuffer` | مشاهده نسخه‌ای از صف |

ظرفیت پیش‌فرض صف ۱۰۰۰، اندازه دسته ۲۰ و فاصله ارسال ۵ ثانیه است. در نسخه CDN ثبت خودکار بازدید، کلیک، فرم، پیمایش و خطا قابل تنظیم است. داده حساس را در ابعاد یا محتوای رویداد ثبت نکنید.


## ثبت خودکار در CDN

تمام گزینه‌های زیر به طور پیش‌فرض فعال هستند. برای غیرفعال کردن همه، مقدار autoTrack را false قرار دهید. متن کپی‌شده و عبارت جستجو ممکن است حساس باشند؛ پیش از فعال‌سازی سیاست حریم خصوصی را بررسی کنید.

| Option | کاربرد |
|---|---|
| `pageView` | بازدید صفحه |
| `clicks` | کلیک |
| `pageExit` | خروج از صفحه |
| `formSubmit` | ارسال فرم |
| `scrollDepth` | عمق پیمایش |
| `rageClicks` | کلیک‌های سریع تکراری |
| `outboundLinks` | پیوند خارجی |
| `jsErrors` | خطای جاوااسکریپت |
| `copyText` | متن کپی‌شده |
| `video` | فعالیت ویدیو |
| `fileDownloads` | دانلود فایل |
| `fieldChanges` | شناسه فیلد بدون مقدار |
| `tabFocus` | تمرکز زبانه |
| `print` | چاپ |
| `deadClicks` | کلیک بدون تعامل |
| `search` | عبارت جستجو |
| `elementVisibility` | مشاهده عنصر برچسب‌دار |
| `idle` | عدم فعالیت |
| `connectivity` | اتصال شبکه |

```javascript
Eye.init({ tenant: 'my-tenant', apiKey: 'tenant-key', endpoint: 'https://api.example.com', autoTrack: { copyText: false, search: false }, idleTimeoutMs: 30000, forceNewSession: false });
```

متدهای رابط سراسری: `init`, `newSession`, `identify`, `track`, `flush`, `getSessionId`, `destroy`.

## تخلیه با بررسی رسید (اختیاری)

برای استفاده از مسیر رسید پایدار سرور API، گزینه `receiptAwareFlush: true` را در `new EyeClient({...})` یا `Eye.init({...})` فعال کنید. رفتار پیش‌فرض تغییر نمی‌کند. هر دسته حداکثر ۱۰۰ رویداد یک نشست دارد و پذیرش و بررسی رسید مجموعاً حداکثر ده ثانیه مهلت دارند. در صورت پذیرش ناقص یا مبهم فقط یک بررسی رسید انجام می‌شود؛ شناسه‌های تأییدشده حذف و رویدادهای باقی‌مانده و دسته‌های ارسال‌نشده برای تخلیه بعدی به بافر بازمی‌گردند. محدودیت ظرفیت و حذف قدیمی‌ترین رویدادها همچنان برقرار است. درخواست‌های هم‌زمان با نشانی و کلید یکسان عملیات فعال را به اشتراک می‌گذارند؛ رویدادهای جدید منتظر تخلیه بعدی می‌مانند. خطا یا نبود مسیر رسید باعث حفظ رویدادهای تأییدنشده و گزارش خطا می‌شود. در این حالت محتوای JSON هنگام Track کپی می‌شود و داده غیرقابل تبدیل به JSON خطا ایجاد می‌کند. تضمین تحویل هنگام خروج از صفحه، ذخیره آفلاین یا ثبت نهایی ایجاد نمی‌شود. [API اصلی](../api/core.fa.md).

برای فعال‌کردن تلاش مجدد محدود، گزینه `receiptMaxAttempts: 3` را همراه با حالت بررسی رسید تنظیم کنید (پیش‌فرض یک تلاش، حداکثر پنج). مهلت ده ثانیه برای کل دسته و تمام تلاش‌ها است. تأخیر نمایی تصادفی از ۵۰ تا ۱۰۰ میلی‌ثانیه شروع می‌شود و Retry-After معتبر بر آن اولویت دارد؛ اگر تأخیر از مهلت باقی‌مانده بیشتر باشد تلاش مجدد در همان تخلیه انجام نمی‌شود. برای درخواست‌های بین مبدأ، سرور باید هدر Retry-After را از طریق CORS در دسترس جاوااسکریپت قرار دهد. لغو با AbortSignal از طریق `client.flush(undefined, undefined, controller.signal)` یا `Eye.flush(controller.signal)` امکان‌پذیر است. خطاهای دائمی و پاسخ رسید نامعتبر تلاش‌های همان تخلیه را متوقف می‌کنند.
