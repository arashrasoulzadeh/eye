# PostgreSQL backups

`postgres-backup.sh` creates custom-format dumps, writes a SHA-256 sidecar, and removes local dumps older than `BACKUP_RETENTION_DAYS` (14 by default).

Set `BACKUP_S3_URI=s3://bucket/eye-backups` to upload both files using the AWS CLI and its standard credentials/environment configuration. S3-compatible endpoints can use normal AWS CLI endpoint options. A backup PVC by itself is not independent object storage.

## Isolated restore drill

Use a **dedicated disposable PostgreSQL server**, never production. The drill credential must be allowed to create and drop databases on that server. Set `DRILL_DATABASE_URL` to its `/postgres` maintenance database using a PostgreSQL URI, not an existing application database. Only explicit TLS/certificate, application-name and connection-timeout query parameters are accepted. Use verified TLS for a remote server and trusted dumps from the controlled backup pipeline. Unset `PGHOSTADDR`, `PGSERVICE` and `PGOPTIONS` before running a drill: nonempty inherited libpq overrides are rejected before database access, even if the maintenance URI is valid.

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

برای تمرین بازیابی فقط از سرور PostgreSQL مجزا و موقت استفاده کنید، نه سرور تولید. مقدار `DRILL_DATABASE_URL` باید URI پایگاه نگهداری `/postgres` آن سرور باشد. پیش از اجرای تمرین، متغیرهای `PGHOSTADDR`، `PGSERVICE` و `PGOPTIONS` را حذف کنید؛ مقدار غیرخالی آن‌ها پیش از دسترسی به پایگاه رد می‌شود، حتی اگر URI معتبر باشد. فایل checksum الزامی است و محتوای فایل دانلودشده مستقل از مسیر قدیمی بررسی می‌شود. اسکریپت پایگاه جدید با نام تصادفی می‌سازد، نام مقصد را بررسی می‌کند و فقط همان پایگاه جدید را در پایان حذف می‌کند. اگر ساخت پایگاه ناموفق باشد هیچ پایگاهی حذف نمی‌شود. در توقف ناگهانی ممکن است پاک‌سازی دستی لازم باشد.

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

## Backup-consistent reconciliation

The scheduled production job also requires `BACKUP_REQUIRE_RECONCILIATION=true`. The backup helper keeps a read-only repeatable-read transaction open, exports its snapshot, captures exact table totals and quota/byte totals plus SHA-256 fingerprints of the first and last 16 rows by stable keys for tenants, sessions, events, pending rows, receipts, aggregate counts and the optional materialized monthly quota table. It supplies the same snapshot to pg_dump, so concurrent writes after the capture cannot change the dump's reconciliation baseline. The manifest includes the source database transaction timestamp and the ciphertext dump digest, is separately encrypted to the same public age recipients, and is published as `.manifest.age` **last**, after the dump and its checksum. An incomplete remote set is not a successful reconciled backup.

Scheduled restore now requires all three objects and `DRILL_REQUIRE_RECONCILIATION=true`. It validates the encrypted manifest against the downloaded dump before creating the isolated database, then compares restored totals and representative fingerprints exactly. A mismatch fails the drill and removes only its disposable database. `backup_snapshot_utc`, `snapshot_age_seconds` and `restore_elapsed_seconds` provide observed recovery metadata; snapshot age is not a measured incident RPO, and database restore time is not full API RTO. Fingerprints are representative, not a full row-by-row validation or signature/provenance guarantee. Source queries have a 15-minute per-statement limit. Count scans and a long-lived MVCC snapshot can add I/O and delay vacuum; measure on staging, monitor database load and provision compatible PostgreSQL clients/versions. Apply migrations before enabling this mode.

Existing manual plaintext or encrypted dump/checksum pairs can still be restored without reconciliation if the requirement is disabled and no manifest is present; never claim that such a drill verifies source equivalence. After the rollout, configure scheduled discovery using the dedicated backup prefix described below. Production storage credentials, backup-specific cross-tenant read privileges, independently escrowed restore keys and a real scheduled run are still operator prerequisites.

## تطابق بازیابی با snapshot پشتیبان

کار زمان‌بندی‌شدهٔ تولید به `BACKUP_REQUIRE_RECONCILIATION=true` نیز نیاز دارد. شمارش دقیق جدول‌ها، مجموع سهمیه و بایت و اثرانگشت SHA-256 نمونهٔ ۱۶ ردیف اول و آخر با کلید پایدار در تراکنش فقط‌خواندنی repeatable-read ثبت می‌شود و pg_dump همان snapshot صادرشده را دریافت می‌کند. نوشتن هم‌زمان پس از ثبت snapshot مبنای مقایسه را تغییر نمی‌دهد. زمان تراکنش و digest فایل رمزگذاری‌شده در manifest رمزگذاری‌شدهٔ `.manifest.age` ذخیره می‌شوند که پس از فایل پشتیبان و checksum منتشر می‌شود.

تمرین زمان‌بندی‌شده با `DRILL_REQUIRE_RECONCILIATION=true` هر سه فایل را نیاز دارد؛ manifest پیش از ساخت پایگاه موقت با digest فایل تطبیق داده می‌شود و سپس مجموع‌ها و اثرانگشت‌ها دقیقاً مقایسه می‌شوند. عدم تطابق باعث شکست تمرین و حذف تنها پایگاه موقت می‌شود. زمان snapshot، سن snapshot و زمان بازیابی گزارش می‌شوند، اما سن snapshot معادل RPO حادثه و زمان بازیابی پایگاه معادل RTO کل API نیست. نمونه‌گیری تضمین مقایسهٔ تمام ردیف‌ها یا اصالت امضاشده نیست. شمارش‌ها و تراکنش طولانی ممکن است سربار I/O و vacuum ایجاد کنند؛ در محیط staging اندازه‌گیری کنید. مهاجرت‌ها، دسترسی خواندن کامل، کلیدهای مجزا و ذخیره مستقل باید آماده باشند. پشتیبان‌های قدیمی بدون manifest فقط در حالت غیراجباری قابل بازیابی هستند و نباید تطابق با مبدأ برای آن‌ها ادعا شود.


## Scheduled backup discovery and freshness

Set repository variable `EYE_BACKUP_PREFIX_URI` to the dedicated S3 backup prefix (for example `s3://bucket/eye-backups`) matching the backup job's destination. Scheduled drills list at most 20 pages (1,000 objects per page), choose the newest timestamped encrypted dump with nonempty checksum and manifest siblings, and then verify the downloaded set. A truncated, invalid or failed listing is an error, not permission to fall back to a partial result. Incomplete newer publications are ignored; the selected snapshot must be fresh. Keep the prefix bounded with an approved storage lifecycle policy, and grant the drill identity list access restricted to that prefix plus read access to its objects. Manual dispatch continues to take an explicit dump URI. Without the prefix, scheduled runs retain the existing `EYE_LATEST_BACKUP_URI` configuration but must still pass freshness verification.

Scheduled runs enforce `EYE_DRILL_MAX_SNAPSHOT_AGE_SECONDS` (default 172800, 48 hours; allowed 1–2678400 seconds). The decrypted reconciliation manifest's database snapshot timestamp is checked **before database creation**. A stale snapshot or one more than five minutes in the future fails closed. Filename time is only a selection hint, not a recovery measurement. This is a freshness budget, not proof that every scheduled backup succeeded, not a measured incident RPO, and not a production SLA. Manual drills may intentionally restore older snapshots. Actual configuration and a successful scheduled run remain operator prerequisites.

## کشف پشتیبان زمان‌بندی‌شده و تازگی snapshot

متغیر مخزن `EYE_BACKUP_PREFIX_URI` را برابر پیشوند اختصاصی S3 مقصد پشتیبان قرار دهید. تمرین زمان‌بندی‌شده حداکثر ۲۰ صفحهٔ هزار شیئی را فهرست می‌کند و جدیدترین پشتیبان رمزگذاری‌شده با checksum و manifest غیرخالی را انتخاب می‌کند. فهرست ناقص یا نامعتبر باعث شکست می‌شود؛ انتشار جدید ناقص نادیده گرفته می‌شود ولی snapshot انتخابی باید تازه باشد. مجوز فهرست و خواندن را به همان پیشوند محدود کنید و چرخهٔ عمر ذخیره را تنظیم کنید. اجرای دستی URI صریح می‌گیرد. بدون پیشوند، تنظیم قبلی `EYE_LATEST_BACKUP_URI` حفظ می‌شود اما کنترل تازگی اجباری است.

متغیر `EYE_DRILL_MAX_SNAPSHOT_AGE_SECONDS` در اجرای زمان‌بندی‌شده به‌طور پیش‌فرض 172800 ثانیه (۴۸ ساعت) است و بازهٔ مجاز 1 تا 2678400 ثانیه است. زمان snapshot پایگاه از manifest رمزگشایی‌شده پیش از ساخت پایگاه موقت بررسی می‌شود؛ snapshot قدیمی یا بیش از پنج دقیقه در آینده رد می‌شود. زمان نام فایل صرفاً راهنمای انتخاب است. این بودجهٔ تازگی تضمین موفقیت همهٔ پشتیبان‌ها، RPO اندازه‌گیری‌شده یا SLA تولید نیست. تمرین دستی می‌تواند پشتیبان قدیمی را بازیابی کند. تنظیم عملیاتی و اجرای موفق زمان‌بندی‌شده همچنان ضروری است.

## Optional restore-duration objective

Set `EYE_DRILL_MAX_RESTORE_SECONDS` in repository variables (or `DRILL_MAX_RESTORE_SECONDS` for a direct script invocation) to an integer from 1 to 3600. An unset value preserves measurement-only behavior. A malformed limit fails before database access; an elapsed restore and reconciliation time above the limit fails the drill and still cleans up the disposable database. This checks an observed duration after verification, not a hard process timeout. The measured interval excludes download, checksum/manifest preflight, cleanup and application recovery. Choose the objective from representative staging measurements; it is not a full service RTO or a production SLA.

## هدف اختیاری مدت بازیابی

متغیر مخزن `EYE_DRILL_MAX_RESTORE_SECONDS` (یا `DRILL_MAX_RESTORE_SECONDS` در اجرای مستقیم اسکریپت) را به عدد صحیح ۱ تا ۳۶۰۰ تنظیم کنید. مقدار خالی فقط زمان را اندازه می‌گیرد. مقدار نامعتبر پیش از دسترسی به پایگاه رد می‌شود؛ عبور زمان بازیابی و تطابق از هدف باعث شکست تمرین و پاک‌سازی پایگاه موقت می‌شود. این کنترل پس از اعتبارسنجی انجام می‌شود و مهلت اجباری فرایند نیست. دریافت فایل، بررسی اولیه، پاک‌سازی و بازیابی برنامه در زمان اندازه‌گیری‌شده نیستند. هدف را با اندازه‌گیری نماینده در staging تعیین کنید؛ این RTO کامل خدمت یا SLA تولید نیست.

## Restore drill health evidence

A successful scheduled or manually dispatched drill publishes the `restore-health` GitHub Actions artifact for 30 days. Its `restore-health.json` contains schema version 1, the verified reconciliation flag, snapshot age in seconds and elapsed restore/verification seconds. The success marker is emitted only after the disposable database has been removed. Failed drills do not publish a success artifact; monitor workflow failures and missing scheduled runs separately. The artifact contains no raw database records, counts, connection strings or credentials. These observations are not incident RPO, full-service RTO or evidence that production drills are configured.

## شواهد سلامت تمرین بازیابی

پس از موفقیت تمرین زمان‌بندی‌شده یا دستی، artifact با نام `restore-health` در GitHub Actions به مدت ۳۰ روز نگهداری می‌شود. فایل `restore-health.json` فقط نسخهٔ ساختار ۱، پرچم تأیید تطابق، سن snapshot به ثانیه و مدت بازیابی و اعتبارسنجی به ثانیه را دارد. نشان موفقیت تنها پس از حذف پایگاه موقت صادر می‌شود. تمرین ناموفق artifact موفقیت منتشر نمی‌کند؛ شکست workflow و عدم اجرای زمان‌بندی‌شده را جداگانه پایش کنید. این فایل رکورد خام، شمارش، رشتهٔ اتصال یا اعتبارنامه ندارد. این اندازه‌گیری‌ها RPO حادثه یا RTO کامل خدمت نیستند و تنظیم تمرین تولید را اثبات نمی‌کنند.
