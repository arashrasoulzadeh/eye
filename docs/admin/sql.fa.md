# مرجع SQL

کاوشگر گویش محدود SQL را روی رویدادهای مستأجر منتخب اجرا می‌کند، نه SQL دلخواه پایگاه داده.

## عبارت‌ها

توابع مجاز: `COUNT, SUM, AVG, MIN, MAX, ROUND, LOWER, UPPER, COALESCE, LENGTH, ABS`.

فیلدها: `event_id, tenant_id, session_id, user_id, type, event_name, timestamp, client_ts, ingest_ts, payload, dims, source, is_aggregated, aggregation_id, experiment_id, variant`.

برای مقدار رشته‌ای می‌توانید از نقل‌قول تکی یا دوتایی استفاده کنید. برای درج همان علامت در رشته، آن را دو بار بنویسید. هر دو شکل به‌عنوان پارامتر پرس‌وجو ارسال می‌شوند؛ نقل‌قول دوتایی در این گویش برای نام فیلد نیست. نام مستعار را با AS مشخص کنید. ویژگی‌ها با `payload.country` یا `dims.country` قابل ارجاع هستند؛ ویژگی بدون پیشوند ابتدا در payload و سپس در dims جستجو می‌شود.

```sql
SELECT dims.country, COUNT(*) AS total FROM events
WHERE type = 'click' GROUP BY dims.country ORDER BY total DESC;
```

کامپایلر عبارت‌های WHERE، JOIN، INNER، LEFT، ON، EXISTS، AND، OR، NOT، IS NULL، IN، BETWEEN، LIKE، GROUP BY، HAVING، ORDER BY، LIMIT، OFFSET و DISTINCT را می‌شناسد. همه ترکیب‌ها الزاماً در هر دو پایگاه داده معتبر نیستند. UNION، INTERSECT، EXCEPT، WITH، INTO، OVER و RETURNING رد می‌شوند.

## محدودیت‌ها

- ۱۶۰۰۰ بایت ورودی و ۵۱۲ توکن.
- مهلت اجرای پنج ثانیه.
- حداکثر ۱۰۰۰ ردیف خروجی؛ پرچم truncated را بررسی کنید.
- کشف ویژگی‌ها از ۲۰۰ رویداد اخیر و حداکثر ۵۰۰ کلید.
- انتخاب مستأجر الزامی است؛ بازه زمانی اختیاری بر زمان ثبت سمت کلاینت اعمال می‌شود.

[کد کامپایلر](https://github.com/arashrasoulzadeh/eye/blob/main/internal/service/query_explorer.go)

خروجی SQL همچنین بودجه ۲ مگابایت دودویی برای داده سریال‌شده ردیف‌ها دارد. ردیف‌ها تقسیم نمی‌شوند و اگر ردیف کامل بعدی در بودجه باقی‌مانده جا نشود، پرچم `truncated` فعال می‌شود. در کشف ویژگی‌ها، فیلدهای JSON بزرگ‌تر از ۲۵۶ کیلوبایت دودویی نادیده گرفته می‌شوند و حداکثر ۵۰۰ کلید مرتب نگهداری می‌شود. خواندن داده از سهمیه مشترک هم‌زمانی تحلیل برای هر مستأجر و کل سرور استفاده می‌کند.
