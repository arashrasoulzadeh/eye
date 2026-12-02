# SDK گو

کلاینت سمت سرور برای ایجاد نشست، ثبت رویداد و ارسال دسته‌ای.

```bash
go get github.com/arashrasoulzadeh/eye/sdk-go
```

```go
client := eyesdk.NewClient(eyesdk.Options{
    Endpoint: "http://localhost:8080",
    APIKey: "tenant-api-key",
    TenantID: "my-tenant",
})
defer client.Close()
ctx := context.Background()
if _, err := client.EnsureSession(ctx); err != nil {
    return err
}
if err := client.Track("purchase", map[string]any{"amount": 99.99}, map[string]any{"plan": "pro"}); err != nil {
    return err
}
return client.Flush(ctx)
```

## متدها و تنظیمات

`SetSessionID` برای بازیابی نشست، `Identify` برای هویت، `Track` برای صف، `Flush` برای ارسال، `BufferLen` و `PeekBuffer` برای عیب‌یابی هستند. `Close` زمان‌بند را متوقف می‌کند و جایگزین ارسال نهایی نیست.

ظرفیت صف، اندازه دسته، فاصله ارسال، کلاینت HTTP و ثبت گزارش قابل تنظیم هستند. خطاهای ارسال را بررسی کنید.

```bash
cd sdk-go
go test -v
```

## تخلیه با بررسی رسید (اختیاری)

برای سرور API دارای مسیر `POST /ingest/receipts`، گزینه `ReceiptAwareFlush: true` را در کلاینت Go فعال کنید. رفتار پیش‌فرض تغییر نمی‌کند. هر درخواست حداکثر ۱۰۰ رویداد یک نشست دارد؛ پذیرش کامل پایان دسته است و پذیرش ناقص یا مبهم باعث یک بررسی رسید می‌شود. فقط شناسه‌های تأییدشده حذف می‌شوند و رویدادهای باقی‌مانده و دسته‌های ارسال‌نشده برای تخلیه بعدی به بافر بازمی‌گردند. هر دسته حداکثر ده ثانیه یا مهلت کوتاه‌تر فراخواننده دارد. در صورت نبود مسیر رسید یا خطا، داده‌های تأییدنشده حفظ و خطا گزارش می‌شود. محدودیت و حذف قدیمی‌ترین داده‌های بافر همچنان برقرار است؛ تضمین تحویل یا ذخیره پایدار سمت کلاینت ایجاد نمی‌شود. پس از Track محتوای payload و dims را تغییر ندهید. رسید تضمین ثبت نهایی یا برابری محتوا نیست. [API اصلی](../api/core.fa.md).
