# PostgreSQL backups

`postgres-backup.sh` creates custom-format dumps, writes a SHA-256 sidecar, and removes local dumps older than `BACKUP_RETENTION_DAYS` (14 by default).

Set `BACKUP_S3_URI=s3://bucket/eye-backups` to upload both files using the AWS CLI and its standard credentials/environment configuration. S3-compatible endpoints can use normal AWS CLI endpoint options. A backup PVC by itself is not independent object storage.

## Isolated restore drill

Use a **dedicated disposable PostgreSQL server**, never production. The drill credential must be allowed to create and drop databases on that server. Set `DRILL_DATABASE_URL` to its `/postgres` maintenance database using a PostgreSQL URI, not an existing application database. Only explicit TLS/certificate, application-name and connection-timeout query parameters are accepted. Use verified TLS for a remote server and trusted dumps from the controlled backup pipeline.

```sh
BACKUP_FILE=/tmp/eye-backup/eye.dump \
DRILL_DATABASE_URL="$ISOLATED_MAINTENANCE_URL" \
bash deploy/backup/restore-drill.sh
```

A matching `.sha256` sidecar is mandatory. The script hashes the downloaded dump itself, irrespective of the original path recorded in the sidecar. It creates a randomly named fresh database, checks the connected database name, restores without cleaning an existing database or applying source owners/ACLs, and drops only the freshly created database on exit. A failed database creation cannot trigger a drop. An abrupt runner termination may leave the randomly named drill database for manual cleanup on the isolated server.

The result includes counts of tenants, sessions, events, pending events, receipts and aggregates, plus summed aggregate counts and pending quota bytes. `restore_elapsed_seconds` measures database creation, restore and readback, not full service RTO. Compare counts to an independently captured backup-consistent baseline; the script does not prove all rows match a production snapshot or measure RPO. For a TimescaleDB backup, set `DRILL_TIMESCALE_VERSION` to the exact source extension release (major.minor.patch) installed on the isolated compatible server. The drill precreates that extension, invokes its pre/post-restore hooks, and verifies that `public.events` is a hypertable. Leave the option unset for plain PostgreSQL. Set `EYE_DRILL_TIMESCALE_VERSION` for scheduled TimescaleDB drills. Do not mix different extension releases or upgrade during a backup.

Required tools: Python 3, `pg_dump`, `pg_restore`, `createdb`, `dropdb` and `psql`. Choose a compatible PostgreSQL client and server version for the dump.

The monthly workflow requires `EYE_DRILL_DATABASE_URL`, object-storage access credentials and `EYE_LATEST_BACKUP_URI` (or manual backup URI). It downloads both objects, requires the checksum and does not receive production database credentials. Configure independent storage, restrict credentials to the dedicated drill environment, and verify an actual scheduled run before claiming recovery readiness. The PR workflow uses only a disposable PostgreSQL fixture with synthetic rows and no production credentials.

## فارسی

اسکریپت پشتیبان فایل PostgreSQL و SHA-256 آن را ایجاد می‌کند و در صورت تنظیم `BACKUP_S3_URI` هر دو را در ذخیره‌سازی شیء بارگذاری می‌کند. PVC به‌تنهایی ذخیره مستقل محسوب نمی‌شود.

برای تمرین بازیابی فقط از سرور PostgreSQL مجزا و موقت استفاده کنید، نه سرور تولید. مقدار `DRILL_DATABASE_URL` باید URI پایگاه نگهداری `/postgres` آن سرور باشد. فایل checksum الزامی است و محتوای فایل دانلودشده مستقل از مسیر قدیمی بررسی می‌شود. اسکریپت پایگاه جدید با نام تصادفی می‌سازد، نام مقصد را بررسی می‌کند و فقط همان پایگاه جدید را در پایان حذف می‌کند. اگر ساخت پایگاه ناموفق باشد هیچ پایگاهی حذف نمی‌شود. در توقف ناگهانی ممکن است پاک‌سازی دستی لازم باشد.

نتیجه شامل تعداد تنانت، نشست، رویداد، رویداد در انتظار، رسید و تجمیع، مجموع تجمیع و حجم سهمیه صف است. زمان گزارش‌شده فقط ساخت، بازیابی و خواندن داده را پوشش می‌دهد، نه RTO کامل خدمت. برای اثبات صحت داده باید با مبنای مستقل هم‌زمان با پشتیبان مقایسه شود؛ RPO اندازه‌گیری نشده است. برای پشتیبان TimescaleDB، مقدار `DRILL_TIMESCALE_VERSION` را برابر نسخه دقیق افزونه مبدأ (major.minor.patch) نصب‌شده روی سرور مجزای سازگار قرار دهید. اسکریپت افزونه را ایجاد می‌کند، توابع قبل و بعد بازیابی را اجرا می‌کند و hypertable رویداد را بررسی می‌کند. برای اجرای زمان‌بندی‌شده مقدار `EYE_DRILL_TIMESCALE_VERSION` را تنظیم کنید. نسخه‌ها را مخلوط نکنید و هنگام پشتیبان ارتقا ندهید. نسخه سازگار ابزارهای PostgreSQL و Python 3 لازم است. گردش‌کار ماهانه به اطلاعات دسترسی محدود سرور تمرین و ذخیره مستقل نیاز دارد و تا اجرای واقعی نباید آمادگی تولید ادعا شود. آزمون PR تنها داده مصنوعی در PostgreSQL موقت را بررسی می‌کند.

## Publication safety

Backups are staged privately on the destination filesystem with unique filenames, even when started in the same second. The dump and portable SHA-256 sidecar are linked without overwriting earlier files; the sidecar is published last. Consumers must verify both files. A failed remote upload preserves the complete local pair for manual retry. An interrupted upload may leave a remote dump without a checksum; do not restore it. The destination directory must be private and support hard links; abrupt termination may leave staging files for manual cleanup. This is not a power-loss or object-storage immutability guarantee.

## ایمنی انتشار پشتیبان

پشتیبان ابتدا در مسیر خصوصی همان فایل‌سیستم با نام یکتا ساخته می‌شود، حتی در اجرای هم‌زمان. فایل و checksum بدون بازنویسی پشتیبان قبلی منتشر می‌شوند و checksum در پایان منتشر می‌شود. هر دو فایل باید بررسی شوند. شکست بارگذاری، جفت کامل محلی را برای تلاش مجدد حفظ می‌کند؛ فایل راه‌دور بدون checksum قابل بازیابی نیست. پوشه باید خصوصی و دارای پشتیبانی hard link باشد؛ توقف ناگهانی ممکن است فایل موقت باقی بگذارد. این روش تضمین قطع برق یا تغییرناپذیری ذخیره شیء نیست.

### Kubernetes scheduled backup

The raw CronJob now uses the published `eye-backup` container (PostgreSQL 17 client and AWS CLI), which runs the canonical script rather than calling pg_dump directly. Pin the image version after publication and match the client to the source server version. Provision the `eye-backup-secrets` Secret in namespace `eye` through your secret manager. It must contain a backup-specific `DATABASE_URL` with read access to all required tables, including RLS-protected rows; it must not be the scoped ingest credential. Set `BACKUP_S3_URI` and the AWS region/credential configuration in that Secret; scheduled production backup now requires independent storage and the public recipient Secret described below. Restrict the storage credential to the backup prefix and keep drill read credentials separate. Provision the existing `eye-backups` PVC with write access for UID/GID 999; verify storage supports hard links and fsGroup or preconfigure permissions. The CronJob prevents overlapping scheduled jobs, has a two-hour deadline, and runs without a service-account token. The image and manifest are CI-checked, but a real Kubernetes job and object-store restore still need operator validation.

### پشتیبان زمان‌بندی‌شده Kubernetes

CronJob از تصویر منتشرشده `eye-backup` با کلاینت PostgreSQL 17 و AWS CLI استفاده می‌کند و همان اسکریپت اصلی را اجرا می‌کند. پس از انتشار نسخه تصویر را ثابت و با نسخه سرور مبدأ سازگار کنید. Secret به نام `eye-backup-secrets` در فضای نام `eye` را از سامانه اسرار تهیه کنید؛ باید `DATABASE_URL` مخصوص پشتیبان با دسترسی خواندن کامل از جمله ردیف‌های RLS داشته باشد، نه اعتبار ingest محدود. در صورت نیاز به ذخیره مستقل، `BACKUP_S3_URI` و تنظیمات منطقه و اعتبار AWS را در Secret قرار دهید. دسترسی به پیشوند پشتیبان محدود و اعتبار خواندن تمرین جدا باشد. PVC موجود `eye-backups` باید برای UID/GID 999 قابل نوشتن و دارای hard link و پشتیبانی fsGroup یا مجوز از پیش تنظیم‌شده باشد. CronJob مانع هم‌پوشانی زمان‌بندی شده، مهلت دو ساعت دارد و توکن حساب خدمت را نصب نمی‌کند. اجرای واقعی در Kubernetes و بازیابی از ذخیره شیء همچنان نیاز به تأیید عملیاتی دارد.

## Encrypted independent backups

Production scheduled jobs require both `BACKUP_REQUIRE_ENCRYPTION=true` and `BACKUP_REQUIRE_REMOTE=true`. Generate an age identity offline and securely escrow its private material; place only its public recipient line(s) in a file mounted as `BACKUP_AGE_RECIPIENT_FILE`. For Kubernetes, provision `eye-backup-recipients` in namespace `eye` with the key `recipients.txt`, and provide `BACKUP_S3_URI` and restricted upload credentials through `eye-backup-secrets`. The backup container never receives the private identity. It streams `pg_dump` directly into age authenticated encryption and publishes a unique `.dump.age` and SHA-256 sidecar of the ciphertext, with no plaintext dump file. Local/manual legacy plaintext mode is still available when encryption is not required and no recipients file is configured. A failed encryption, dump or upload cannot be reported as a successful backup.

For an isolated restore, verify the encrypted pair, then set `DRILL_REQUIRE_ENCRYPTION=true` and `DRILL_AGE_IDENTITY_FILE` to a protected private identity file available only to the drill. The script detects the age header even when the object has been renamed; plaintext is rejected when required. It streams decryption into pg_restore without writing plaintext to disk. Failed authentication or restore drops only the freshly created drill database. Scheduled/manual GitHub restore workflow uses a PostgreSQL 17 image and requires the `EYE_DRILL_AGE_IDENTITY` secret plus the existing drill database and object-store credentials. Keep the identity outside the backup cluster and rotate recipients only after confirming recoverability of older backups. Ciphertext checksums detect corruption, not provenance or deletion; use restricted storage access, versioning/immutability and independent key custody as appropriate. Actual independent storage and scheduled recovery still require operator provisioning and validation.

## پشتیبان رمزگذاری‌شده و مستقل

کار زمان‌بندی‌شدهٔ تولید به `BACKUP_REQUIRE_ENCRYPTION=true` و `BACKUP_REQUIRE_REMOTE=true` نیاز دارد. هویت age را خارج از خوشه ایجاد و کلید خصوصی را به‌صورت امن نگهداری کنید؛ فقط گیرندهٔ عمومی را در فایل `BACKUP_AGE_RECIPIENT_FILE` قرار دهید. در Kubernetes، Secret به نام `eye-backup-recipients` با کلید `recipients.txt` و Secret موجود `eye-backup-secrets` با مقصد `BACKUP_S3_URI` و اعتبار محدود بارگذاری لازم است. کانتینر پشتیبان کلید خصوصی دریافت نمی‌کند. داده مستقیماً از pg_dump به رمزگذاری احرازاصالت‌شدهٔ age می‌رود و فقط فایل `.dump.age` و checksum متن رمز منتشر می‌شوند. حالت محلی قدیمی بدون رمزگذاری در صورت غیراجباری بودن و نبود گیرنده باقی می‌ماند.

برای تمرین مجزا، `DRILL_REQUIRE_ENCRYPTION=true` و `DRILL_AGE_IDENTITY_FILE` را تنظیم کنید. رمزگشایی مستقیماً به pg_restore انجام می‌شود و متن ساده روی دیسک نوشته نمی‌شود. شکست رمزگشایی یا بازیابی فقط پایگاه موقت تازه را حذف می‌کند. گردش‌کار GitHub به Secret `EYE_DRILL_AGE_IDENTITY` علاوه بر اعتبارهای مجزای پایگاه تمرین و ذخیره شیء نیاز دارد. کلید را خارج از خوشهٔ پشتیبان نگه دارید و پیش از چرخش گیرنده، بازیابی پشتیبان‌های قبلی را بررسی کنید. checksum تضمین منشأ یا جلوگیری از حذف نیست؛ اجرای واقعی نیازمند تنظیم و اعتبارسنجی اپراتور است.
