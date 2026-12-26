# مبنای عملکرد محلی

این نتایج در ۲۰۲۶-۱۲-۲۶ روی لینوکس amd64 با پردازنده AMD EPYC 9V74
و نسخه main با شناسه 705fff09 اندازه‌گیری شده‌اند. هر مقدار میانه پنج اجرای
تک‌مرحله‌ای SQLite است. داده‌های گزارش ابعاد و بازدید صفحه شامل ۱۰٬۰۰۰ رویداد
هستند. اندازه دسته‌های صف در نام آزمون مشخص است. این نتایج ظرفیت PostgreSQL،
دریافت پایدار یا اهداف تولید را اثبات نمی‌کنند.

از ریشه مخزن با Go 1.26 اجرا کنید.

```bash
go test ./internal/service -run '^$' \
  -bench 'Benchmark(PageViewReport|DimensionSummary|IngestQueueDrain|IngestQueueEnqueue)$' \
  -benchtime=1x -count=5 -benchmem
```

| بنچمارک | میانه میلی‌ثانیه | میانه بایت | میانه تخصیص |
|---|---:|---:|---:|
| DimensionSummary/summary | 9.554 | 15,136 | 161 |
| DimensionSummary/summary_trend | 21.728 | 115,640 | 1,606 |
| DimensionSummary/cached_summary_trend | 0.006 | 13,504 | 4 |
| IngestQueueDrain/backlog_100 | 2.185 | 124,336 | 1,374 |
| IngestQueueDrain/backlog_1000 | 7.004 | 685,568 | 7,538 |
| IngestQueueDrain/backlog_10000 | 44.430 | 3,387,096 | 37,202 |
| IngestQueueEnqueue/events_100 | 3.262 | 827,712 | 5,885 |
| IngestQueueEnqueue/events_1000 | 84.292 | 8,249,048 | 58,570 |
| PageViewReport/dimension_scan | 266.603 | 25,495,904 | 550,091 |
| PageViewReport/page_view_stream | 132.385 | 15,066,032 | 410,232 |

برای آزمون دریافت پایدار و سهمیه PostgreSQL از گردش‌کارهای
`open-loop-ingestion` و `performance-profiles` در محیط مجزا استفاده کنید.
نرخ عرضه و ثبت، افت، تأخیر، سن صف، تلاش مجدد و منابع پایگاه داده را ثبت کنید.
آزمون طولانی و بازیابی را جدا اجرا کنید. پیش از تغییر تنظیمات، داده و بار
هم‌زمان نماینده را بررسی کنید.
