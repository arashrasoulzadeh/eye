# مرجع پیکربندی

فهرست کلیدهای ساختار پیکربندی و مقادیر پیش‌فرض کد. همه کلیدهای جدول با نام بزرگ متغیر محیطی (مانند `ENABLE_POSTGRES_RLS`) قابل تنظیم هستند. اسرار را در مخزن ثبت نکنید.

| کلید | پیش‌فرض |
|---|---|
| `port` | `8080` |
| `db_path` | `"eye.db"` |
| `db_driver` | `"sqlite"` |
| `database_url` | — |
| `cors_origins` | — |
| `api_key_ttl_hours` | — |
| `broker_url` | — |
| `broker_stream` | `"eye-events"` |
| `broker_group` | `"eye-consumers"` |
| `broker_consumer` | `"eye-server"` |
| `enable_postgres_rls` | — |
| `admin_key` | `"dev-insecure-admin-key"` |
| `api_key_salt` | `"dev-insecure-salt"` |
| `retention_hours` | `24*30` |
| `snapshot_dir` | `"./snapshots"` |
| `pii_fields` | — |
| `pii_detection` | — |
| `schema_mode` | — |
| `dead_letter_notify_url` | — |
| `smtp_host` | — |
| `smtp_port` | — |
| `smtp_from` | — |
| `smtp_user` | — |
| `smtp_password` | — |
| `otlp_exporter_endpoint` | — |
| `geoip_database_path` | `""` |
| `model_registry_dir` | `"./models"` |

برای ADMIN_KEY، API_KEY_SALT و DATABASE_URL امکان استفاده از پسوند _FILE وجود دارد.

اگر مسیر صریح فایل اسرار تنظیم شده باشد ولی فایل خواندنی نباشد یا مقدار آن خالی باشد، بارگذاری پیکربندی با خطا متوقف می‌شود. در این حالت مقدار قدیمی یا پیش‌فرض جایگزین نمی‌شود. پیش از فعال‌سازی RLS، آزمون جداسازی مستأجران و نقش پایگاه داده را بررسی کنید.
