# آزمون و سنجش عملکرد

## آزمون سرور

```bash
go test ./... -v
go test ./tests/server -coverpkg=./internal/... -coverprofile=coverage.out
go tool cover -func=coverage.out
```

## آزمون SDK و پنل

```bash
(cd web-sdk && npm test)
(cd sdk-go && go test -v)
(cd admin && npm test)
```

آزمون‌ها دریافت رویداد، محدودیت نرخ، نشست، جریان زنده، هشدار، گروه کاربران و رفتار صف SDK را بررسی می‌کنند.

## بنچمارک

```bash
go test ./tests/server -bench=. -benchmem -benchtime=10s
```

نتایج به سخت‌افزار، پایگاه داده و بار وابسته‌اند؛ اعداد نمونه تضمین عملکرد نیستند.

## کنترل هم‌زمانی و جداسازی داده‌ها

```bash
go test -race ./internal/service -run '^(TestDimensionSummary|TestExplorer)' -count=1
go test ./internal/service -run '^$' -bench '^BenchmarkDimensionSummary' -benchmem -count=3 -benchtime=1s
```

نتایج بنچمارک CI در خروجی `analytics-benchmarks` ثبت می‌شوند. برای تأیید آمادگی تولید، آزمون PostgreSQL/TimescaleDB، جداسازی مستأجران، بار واقعی و تأخیر صدک‌های ۵۰، ۹۵ و ۹۹ را در محیط آزمایشی اندازه‌گیری کنید. نتایج SQLite جایگزین این آزمون‌ها نیستند.
