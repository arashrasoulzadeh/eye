# Terraform deployment configuration

The module creates the namespace and installs the Eye Helm chart. It does not create external database or authentication Secrets, provision database roles, run migrations, or validate the actual ingress/controller or certificate.

## External Secret references and multi-replica deployments

Create the target namespace and provision the Secrets through the approved secret manager (or import an existing namespace into Terraform state before using the module). The namespace managed by this module must already contain the referenced Secrets before workloads start. Do not put real secret values into version-controlled variables or pass them on the command line.

Example non-secret variable settings:

```hcl
namespace                = "eye"
existing_auth_secret     = "eye-auth"
existing_database_secret = "eye-db"
database_migration_mode  = "external"
enable_postgres_rls      = true
server_replicas          = 2
ingress_require_tls      = true
ingress_tls_secret_name  = "eye-ingress-tls"
admin_host               = "eye.example.com"
api_host                 = "eye-api.example.com"
```

The authentication Secret needs `ADMIN_KEY` and `API_KEY_SALT`. The external database Secret needs `DATABASE_URL` and, for multiple API replicas, `INGEST_DATABASE_URL`. Provision the external PostgreSQL database and separate roles and run migrations as described in the [deployment guide](../../docs/operations/deployment.md) before deploying runtime replicas. The TLS Secret must contain a certificate valid for both hosts. Secret contents, database access and ingress TLS enforcement are not verified by Terraform plan.

Existing single-replica inline authentication deployments remain supported with both `admin_key` and `api_key_salt`. Existing inline database URLs and bundled PostgreSQL remain available for legacy deployments. Do not combine existing Secret references with their inline equivalents. Multiple replicas require the existing database Secret, external migration mode and RLS. If TLS is terminated externally, the legacy ingress default remains available; explicitly configure and verify the intended TLS path. Sensitive Terraform variables do not prevent persistence in Terraform state; protect the state and prefer external Secret references.

Run `terraform init -backend=false`, `terraform validate` and `terraform test` from this directory. The mocked-provider tests require Terraform 1.7 or later and do not deploy infrastructure. Always review the actual plan, verify staging readiness and routing, and follow the operator-approved migration and rollback procedure before production changes.

## فارسی

ماژول Terraform فضای نام و Helm release را مدیریت می‌کند و خودش Secret خارجی، نقش‌های پایگاه داده، مهاجرت یا گواهی TLS را ایجاد و اعتبارسنجی نمی‌کند. برای تنظیمات نمونهٔ بالا، Secret احراز هویت با کلیدهای `ADMIN_KEY` و `API_KEY_SALT` و Secret پایگاه داده با `DATABASE_URL` و برای چند نمونه با `INGEST_DATABASE_URL` لازم است. Secretها باید در فضای نام مقصد پیش از شروع workload موجود باشند. فضای نام موجود را در صورت نیاز به state وارد کنید. مهاجرت و نقش‌های مجزا را طبق [راهنمای استقرار](../../docs/operations/deployment.fa.md) آماده کنید. گواهی TLS باید هر دو نام میزبان را پوشش دهد.

حالت قدیمی تک‌نمونه با هر دو مقدار احراز هویت مستقیم حفظ شده است؛ آن را با Secret خارجی ترکیب نکنید. چند نمونه به Secret خارجی پایگاه داده، مهاجرت external و RLS نیاز دارد. مقادیر حساس ممکن است در state باقی بمانند؛ state را محافظت کرده و از ارجاع به Secret خارجی استفاده کنید. آزمون `terraform test` با providerهای شبیه‌سازی‌شده به Terraform 1.7 یا جدیدتر نیاز دارد و زیرساختی ایجاد نمی‌کند. plan واقعی و استقرار staging را پیش از تغییر تولید بررسی کنید.

## Privacy controls

Terraform forwards the existing Helm controls for PII redaction and session metadata. The defaults are unchanged (empty field list and disabled redaction/detection/suppression flags). For a deployment requiring stricter minimization, review and explicitly configure the following non-secret variables:

```hcl
pii_fields                  = "user_id,email"
pii_detection               = true
session_disable_ip          = true
session_disable_user_agent  = true
session_disable_device_info = true
```

These settings apply the existing server behavior; they do not erase historical data or anonymize every event. Validate ingestion, reports, and session behavior in staging before production rollout.

### کنترل‌های حریم خصوصی

Terraform تنظیمات موجود Helm برای حذف فیلدهای اطلاعات شخصی و محدود کردن فرادادهٔ نشست را منتقل می‌کند. پیش‌فرض‌ها تغییر نکرده‌اند. تنظیمات نمونهٔ بالا را متناسب با سیاست حریم خصوصی خود بررسی و در صورت نیاز فعال کنید. این تنظیمات داده‌های تاریخی را پاک نمی‌کنند و ناشناس‌سازی کامل نیستند. پیش از استقرار تولید، دریافت رویداد، گزارش‌ها و رفتار نشست را در staging بررسی کنید.
