# API تحلیل‌ها

همه مسیرهای زیر با احراز هویت مدیر ثبت شده‌اند. tenant_id را مشخص کنید. زمان‌ها میلی‌ثانیه یونیکس هستند.

| Route | HTTP | پارامتر و رفتار |
|---|---|---|
| `/analytics/funnel` | POST | بدنه JSON مستأجر، مراحل غیرخالی و زمان |
| `/analytics/funnel/pinned` | GET / POST / DELETE | خواندن، جایگزینی یا پاک‌کردن قیف؛ نام و دو مرحله متمایز برای POST |
| `/analytics/funnel/suggested` | GET | مستأجر و بازه زمانی |
| `/analytics/retention` | GET | دانه‌بندی روزانه پیش‌فرض یا هفتگی؛ بازه زمانی |
| `/analytics/views` | GET / POST | فهرست یا ذخیره مدل نما؛ مستأجر الزامی |
| `/analytics/session-events` | GET | رویدادها در هر نشست |
| `/analytics/devices` | GET | تفکیک دستگاه |
| `/analytics/top-n` | GET | نام رویداد، حد پیش‌فرض ۱۰ |
| `/analytics/sliding-window` | GET | نام رویداد الزامی؛ پنجره پیش‌فرض ۶۰ ثانیه |
| `/analytics/distinct-sessions` | GET | نام رویداد؛ تعداد نشست متمایز |
| `/analytics/percentiles` | GET | صدک رویدادهای نشست |
| `/analytics/geography` | GET | بعد پیش‌فرض کشور |
| `/analytics/buckets` | GET | نام رویداد، بازه پیش‌فرض ساعت، زمان آغاز و پایان صعودی الزامی |

نکته: هندلر views شاخه‌های PUT و DELETE با شناسه مسیر دارد، اما ثبت مسیر فعلی فقط /analytics/views است؛ دسترسی به زیرمسیر را تضمین نمی‌کنیم.

برای قیف نمونه:

```json
{"tenant_id":"example","steps":["page_view","purchase"],"from_ts":1700000000000,"to_ts":1700086400000}
```


## شاخص‌های محاسباتی

مسیر `GET /analytics/calculated-metric` به احراز هویت مدیر، `tenant_id`، `from_ts` و `to_ts` بر حسب میلی‌ثانیه یونیکس (حداکثر ۳۱ روز)، `left_event`، `right_event`، `left_kind` و `right_kind` (مقادیر `events` یا `sessions`) و `operation` (مقادیر `sum`، `difference`، `ratio`، `percent`) نیاز دارد. شمارش هر دو عملوند از رویدادهای غیرتجمیعی نگهداری‌شده در یک خواندن پایگاه داده انجام می‌شود؛ شناسه نشست خالی شمارش نمی‌شود. پاسخ شامل `left`، `right` و `value` است؛ تقسیم بر صفر `null` برمی‌گرداند. درصد حاصل تقسیم عملوند اول بر دوم ضربدر ۱۰۰ است، نه نرخ تبدیل قیف. ورودی نامعتبر ۴۰۰ و خطای خواندن ۵۰۳ برمی‌گرداند. تعریف‌های قابل استفاده مجدد به صورت گزارش ذخیره‌شده تنانت با `kind=calculated-metric-v1` و مجوز نوشتن موجود ذخیره می‌شوند. رابط از انتخابگر تنانت و بازه زمانی سراسری استفاده می‌کند.
