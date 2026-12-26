# Testing & Benchmarks

## Test Structure

```
tests/
├── server/           # Go integration/unit tests
│   ├── *_test.go
│   └── fixtures/
├── web/              # Web SDK tests (Vitest)
│   ├── sdk.test.ts
│   └── parity.test.ts
└── admin/            # Admin panel tests (Vitest)
    └── src/**/*.test.tsx
```

## Go Tests

### Run All Tests
```bash
go test ./... -v
```

### Coverage
```bash
# With internal package coverage
go test ./tests/server -coverpkg=./internal/... -coverprofile=coverage.out
go tool cover -func=coverage.out
go tool cover -html=coverage.out -o coverage.html
```

### Coverage interpretation

Use the coverage report from the exact commit under review. Historical sample values are not release evidence.

### Key Test Files

| File | Purpose |
|------|---------|
| `handler_test.go` | Core handler integration tests |
| `ingest_handler_test.go` | Event ingestion (sync/async) |
| `ingest_ratelimit_test.go` | Tier-based rate limiting |
| `ingest_sampling_test.go` | Adaptive sampling |
| `live_counters_test.go` | Live counter hub |
| `live_counters_grpc_test.go` | gRPC streaming |
| `stream_test.go` | Channel stream + aggregates |
| `stream_pipeline_test.go` | Async pipeline |
| `alert_test.go` | Alert rules + webhook |
| `cohort_test.go` | Cohort CRUD + materialization |
| `experiment_test.go` | A/B testing assignment |
| `anomaly_test.go` | Z-score anomaly detection |
| `replay_test.go` | Event replay |
| `snapshot_test.go` | Backup/restore |
| `webhook_retry_test.go` | Retry + dead letter |
| `config_test.go` | Configuration loading |

### Test Patterns

**Table-driven tests:**
```go
func TestIngestServiceRejectsOverTenantTierLimit(t *testing.T) {
    tests := []struct {
        name     string
        tier     string
        limit    int
        events   int
        wantAccept int
    }{
        {"free tier", "free", 50, 60, 50},
        {"growth tier", "growth", 1000, 1100, 1000},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) { ... })
    }
}
```

**Real DB (SQLite in-memory):**
```go
db, _ := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
repo := repository.New(db)
repo.Migrate()
```

**bufconn for gRPC:**
```go
lis := bufconn.Listen(1024 * 1024)
gs := grpc.NewServer()
eyev1.RegisterCollectorServer(gs, server)
go gs.Serve(lis)

conn, _ := grpc.DialContext(ctx, "", grpc.WithContextDialer(bufDialer), grpc.WithTransportCredentials(insecure.NewCredentials()))
client := eyev1.NewCollectorClient(conn)
```

## Web SDK Tests

```bash
cd web-sdk
npm test
```

### Test Coverage
- Ring buffer overflow (drops oldest)
- Batch flush triggering
- Session persistence (localStorage)
- Identify merging into dims
- Payload validation (debug mode)
- Wire format conversion (camelCase → snake_case)
- Cross-SDK parity (shared test vectors in `tests/fixtures/`)

## Admin Panel Tests

```bash
cd admin
npm test
```

### Test Coverage
- Component unit tests (Card, Button, Combobox, DataTable, Chart, Toast, ConfirmDialog)
- Page integration tests (cohorts, alerts, settings, tenants, sessions)
- API client tests (`lib/api.test.ts`)
- React Testing Library + Vitest + JSDOM

### Known Issues
- `EventSource` not defined in JSDOM for SSE components (`LiveCounter`, `LiveSession`)
- Workaround: mock `EventSource` or use `msw` for integration tests

## Benchmarks

### Run Benchmarks
```bash
go test ./tests/server -bench=. -benchmem -benchtime=10s
```

### Example Benchmarks
```go
func BenchmarkIngestService(b *testing.B) {
    svc := newTestIngestService()
    events := makeTestEvents(100)
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        svc.Ingest(events)
    }
}

func BenchmarkUpsertAggregateCount(b *testing.B) {
    db := newTestDB()
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        UpsertAggregateCount(db, "t1", "click", `{"platform":"web"}`)
    }
}
```

### Analytics benchmarks and race checks

```bash
go test -race ./internal/service -run '^(TestDimensionSummary|TestExplorer)' -count=1
go test ./internal/service -run '^$' -bench '^BenchmarkDimensionSummary' -benchmem -count=3 -benchtime=1s
```

Page-view reports also have a local SQLite comparison benchmark:

```bash
go test ./internal/service -run '^$' -bench '^BenchmarkPageViewReport$' -benchmem -count=3
```

The fixture contains 10,000 page views. The dedicated stream additionally computes distinct users and sessions. Compare allocations and elapsed time on the same machine. This microbenchmark does not establish PostgreSQL capacity or a production SLO.

The scheduled Performance Profiles workflow uploads `analytics-benchmarks.txt` in the `go-performance-measurements` artifact. Compare runs using identical hardware, Go versions, data and database configuration.

## CI/CD pipeline

The [CI workflow](https://github.com/arashrasoulzadeh/eye/blob/main/.github/workflows/ci.yml) runs Go tests, targeted race tests, SDK checks, admin lint and build, deployment script checks, and strict bilingual documentation validation. The separate Docker Compose E2E workflow checks the integrated stack.

## Independently paced PostgreSQL API fixture

The `Open-loop PostgreSQL Ingestion` workflow starts an actual server with separate migration, runtime and scoped ingest roles in a disposable TimescaleDB database. The offered workload and selective retries use `/ingest/stream`, which maintains aggregate counts; the ordinary `/ingest` route intentionally does not. Four independently paced producers offer 30 synthetic events each per 100 ms for 100 rounds (nominal 1,200 events/s, 12,000 offered events). Eight HTTP workers and a 16-batch waiting queue bound client concurrency and buffering; a full queue causes a recorded client drop, not delayed pacing. Payloads contain synthetic UTF-8 data and low-cardinality dimensions. The initial offered-load phase is followed by receipt reconciliation and one selective recovery pass after initial drain; retries reuse unchanged identities/content and never knowingly resend confirmed events. Future Retry-After deadlines defer retry work. Receipt reconciliation is paced separately below the default lookup rate and uses bounded, cancellation-aware Retry-After handling for HTTP 429. No production credentials or external load targets are accepted.

The profile-specific `postgres-open-loop-*` artifacts report offered, attempted, client-dropped, confirmed and unconfirmed counts, request p50/p95/p99, scheduled-to-response p95 (including client queue delay), retries, sample/rejection counts, sampled pending depth/age, database transaction and I/O counter deltas, per-tenant totals and elapsed times. Receipt confirmation is reconciled against the exact raw event/receipt identities, session counters, aggregate and minute bucket totals and materialized quota usage. The test allows measured load shedding; it must never mistake an offered event for a durable event or accept a receipt/materialization mismatch. This ten-second synthetic offer window is not a staging endurance result, production capacity measurement, CPU/RSS profile or SLA. Use the actual observed numbers from the workflow before making configuration decisions.

### Matched drain comparison

The open-loop workflow runs eight independent jobs with a fresh disposable database in each. The balanced profiles `fixed` and `adaptive` retain drain floor 500, adaptive cap 0 or 1000, four independent producers and four tenants. `adaptive-skewed` assigns three producers to one hot tenant (9,000 offered events) and one to a quieter tenant (3,000 offered events), with quotas proportional to the offered work. These three baseline profiles explicitly use sampling depths 50/200. A fourth `adaptive-raised-sampling` profile uses depths 100/500 and is matched to `adaptive` in every other configured workload and drain parameter. The acceptance probabilities remain 100%, 50%, and 10%; higher thresholds are an experimental choice, not a production recommendation. All four profiles retain 12,000 total offers at nominal 1,200 events/s, the same bounded retry pass, and exact receipt, event, session, aggregate, bucket and quota reconciliation. Each tenant must confirm some events; this is a basic liveness check, not a fairness or capacity guarantee. Each job requires matching `OPEN_LOOP_PROFILE`, `OPEN_LOOP_WORKLOAD`, and `OPEN_LOOP_SAMPLING` markers and one `OPEN_LOOP_TENANT` and `OPEN_LOOP_TENANT_REQUESTS` line per tenant. It publishes its own `postgres-open-loop-<label>` artifact. Compare per-tenant admission, latency and retry outcomes, overall throughput, queue age, sampling and request amplification across repeated runs. This bounded comparison does not establish a production SLO or isolate query and intelligence workloads. Manual workflow dispatch repeats all eight profiles; no external targets are permitted.

A fifth profile, `adaptive-burst`, retains the baseline adaptive drain and sampling settings, four tenants, and the same 12,000 offers over a nominal ten-second window. Independent producers schedule 4,800 events over four seconds (1,200/s), 2,400 over one second (2,400/s), then 4,800 over five seconds (960/s). Absolute deadlines and bounded client queues remain independent of admission. Each job requires an `OPEN_LOOP_PACING` marker; the burst job additionally requires all three `OPEN_LOOP_PHASE` records, with exact offered/attempted/dropped and initial/final confirmation accounting and initial HTTP latency by scheduled phase. Phase attribution is by original offer schedule, not the wall-clock time at which a request finishes. These short burst/recovery observations do not constitute a multi-hour soak test or guarantee recovery within the lower-load phase. The burst profile also reports `OPEN_LOOP_RETRY_PHASE` for each original offer cohort: retry request/event/error counts and the earliest/latest actual retry-start offsets (milliseconds from the selective retry pass start). Zero requests imply zero offsets, not an observed start. The counts reconcile with the overall retry pass; the offsets describe scheduling, not durable confirmation or queue recovery.

A sixth `adaptive-concurrent-queries` profile matches the steady balanced adaptive baseline (50/200 sampling depths, drain floor 500/cap 1000). Four independent reader producers schedule ten fresh admin-authenticated `/query` requests each at one request/s per tenant during the offered-load window. Each request is scoped to the tenant and its session, requests at most 20 events, and has a two-second deadline and a 64 KiB response bound. Bounded reader queues and independent pacing preserve the ingestion schedule. The fixture reconciles query offers, attempts, drops, successful/failed responses and returned row identities; each tenant must obtain a nonempty successful response. Every returned identity must match the exact tenant/session and final durable event/receipt oracle. `OPEN_LOOP_READERS` identifies the selected profile, and `OPEN_LOOP_QUERY` records reader counts and initial HTTP latency percentiles separately from ingestion. The other seven profiles run without these readers. This is a scoped administrator-read contention experiment, not tenant-key query authorization, a million-row query benchmark or comprehensive intelligence/pool isolation validation.

A seventh profile, `adaptive-burst-newest-first`, matches `adaptive-burst` except that the eligible, unconfirmed retry batches are stably sorted by descending original offer deadline before the same eight-worker selective retry pass. Equal deadlines retain their collection order. The other seven profiles explicitly retain initial HTTP result collection order (`completion`). Receipt lookups, retry eligibility, event IDs and content, worker count, pacing and exact reconciliation remain unchanged. The `OPEN_LOOP_RETRY_ORDER` marker identifies the profile; compare the actual `OPEN_LOOP_RETRY_PHASE` start ranges, confirmations and errors, rather than assuming worker starts are strictly ordered. This changes only the disposable test scheduler, not production SDK or server retry policy. Independent runners require repeated comparisons before any causal or production conclusion.

An eighth profile, `adaptive-burst-paced-retries`, matches `adaptive-burst` with the original completion-order retry selection, but waits 20 ms between successful handoffs to the same eight workers through an unbuffered channel. This bounds dispatch pressure without catch-up bursts; it does not promise exact HTTP start intervals. The other seven profiles retain the unpaced pass, including the newest-first alternative. The fixture rejects a combined newest-first/paced experiment. Selected unconfirmed batches, event identities, retry eligibility, deadlines, receipt lookups and durability checks remain unchanged. `OPEN_LOOP_RETRY_PROFILE` identifies the configured gap, and `OPEN_LOOP_RETRY_PASS` records total retry requests and elapsed pass time. Compare those with the actual per-cohort starts, confirmations, errors, queue pressure and overall elapsed time. The 20 ms gap is experimental and not a production recommendation.

### Verified #176 run

The [successful CI run](https://github.com/arashrasoulzadeh/eye/actions/runs/47585353231) on December 6, 2026 offered and attempted 12,000 events in 9.976 seconds, with zero client drops. The initial phase confirmed 3,226 receipts (322.57 events/s) and sampled/rejected 8,774 events. One selective recovery pass attempted 8,774 events in 362 requests; 184 retry requests had a non-200 status or error. Final confirmation was 5,567 events and receipts, with 6,433 unconfirmed offers (not loss of accepted events). Per-tenant confirmed totals were 1,401, 1,384, 1,387 and 1,395. Exact event, receipt, counter and quota reconciliation passed.

Initial request p50/p95/p99 were 10.659/66.948/119.966 ms and scheduled-to-response p95 was 67.382 ms. Sampled peak queue depth was 2,071; sampled oldest age was 3,806 ms and initial drain took 1.005 s. Total elapsed time was 38.274 s (145.45 confirmed events/s including reconciliation and recovery). Database counter deltas were 6,553 commits, zero rollbacks and deadlocks, 122 blocks read, 719,310 cache hits and zero temporary bytes. This is one short CI run with drain floor 500, not sustained production capacity or CPU/RSS profiling. Production defaults and staging backlog remain unchanged.

### Verified #270 request-cost run

The [successful open-loop workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48517834749) on December 10, 2026 tested commit `7bc2dbc8c03814eecb8914a2fe71e8b26fb58f29` with the same nominal 1,200 events/s offer profile. It attempted all 12,000 offers in 9.975 s without client drops. Initial confirmation was 3,327 (333.28 events/s); 8,673 were sampled and rejected. The selective recovery pass attempted 8,673 events in 357 requests, of which 206 returned a non-200 status or error. Final confirmation was 6,467, with 5,533 unconfirmed offers, not loss of acknowledged writes. Exact durable reconciliation passed.

The fixture counted 400 initial ingest, 357 retry ingest, 400 initial receipt and 400 final receipt requests. None of the 800 receipt requests returned 429. Ingest-only request amplification was 1.8925×, and ingest plus receipt request amplification was 3.8925× relative to initial ingest requests. These ratios exclude setup and other non-ingestion fixture calls.

HTTP p50/p95/p99 were 7.132/21.508/27.091 ms. Sampled peak pending depth was 2,924 and oldest age 5,896 ms; initial drain took 0.252 s. Total elapsed time was 39.077 s, or 165.49 confirmed events/s including reconciliation and recovery. Database deltas included 6,329 commits, zero rollbacks and deadlocks, 36 blocks read, 1,052,034 cache hits and zero temporary bytes. Per-tenant confirmed counts were 1,638, 1,645, 1,593 and 1,591.

The observed sample/rejection count and queue pressure justify a controlled comparison of sampling and drain policies, not changing production defaults. Both #176 and #270 are short disposable CI runs, not evidence of sustained 1,000 confirmed events/s or an established SLO.

### Verified #273 matched comparison

Both jobs in the [successful open-loop workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48761550014) on December 11, 2026 tested commit `320564f0d410939997354842bc5c819eacc604d8`. Each attempted 12,000 events at a nominal 1,200 events/s without client drops; exact durable reconciliation passed in both disposable databases.

| Measurement | Fixed (cap 0) | Adaptive (cap 1000) |
|---|---:|---:|
| Initial confirmed / sampled | 3747 / 8253 | 3895 / 8105 |
| Final confirmed / unconfirmed | 4974 / 7026 | 7027 / 4973 |
| Initial confirmed events/s | 375.06 | 390.22 |
| Overall confirmed events/s | 135.32 | 194.16 |
| HTTP p50/p95/p99 (ms) | 14.987/54.229/73.247 | 10.432/46.154/133.062 |
| Scheduled-to-response p95 (ms) | 54.849 | 47.142 |
| Sampled peak queue / oldest (ms) | 1140 / 2081 | 2917 / 2736 |
| Initial drain (s) | 1.008 | 0.503 |
| Retry requests / non-200 or errors | 359 / 187 | 390 / 230 |
| Ingest-only / total request amplification | 1.8975 / 3.8975 | 1.9750 / 3.9750 |
| Total elapsed (s) | 36.757 | 36.191 |

Both jobs made 400 initial ingest requests and 800 receipt requests without a receipt 429. Adaptive confirmed 41.3% more events in this pair, but its sampled peak queue, oldest age, p99 latency and request amplification were higher. Unconfirmed offers are not loss of acknowledged writes. These jobs ran independently on CI runners, not on identical controlled hardware. Repeat the matched profiles and measure staging resource usage and durability before tuning production defaults. No SLO or sustained throughput target is established by this pair.

### Verified #283 tenant-distribution comparison

All three jobs in the [successful workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48801889318) on December 11, 2026 tested commit `9beaf83887cd34a72ecbb0fe87a0ec815303cb43`. Each ran on an independent disposable CI runner/database, with nominal 1,200 offered events/s, four producers, no client drops, no initial transport/response errors, and exact durable reconciliation.

| Profile | Offered / attempted | Initial confirmed / sampled | Final confirmed / unconfirmed | Confirmed/s overall | HTTP p50/p95/p99 (ms) | Peak pending / oldest (ms) | Total request amplification |
|---|---:|---:|---:|---:|---:|---:|---:|
| Fixed balanced | 12000/12000 | 3738/8262 | 4547/7453 | 129.62 | 20.856/42.875/86.123 | 624/1325 | 3.9775 |
| Adaptive balanced | 12000/12000 | 4069/7931 | 5672/6328 | 160.28 | 15.250/28.133/61.081 | 1341/1116 | 3.9275 |
| Adaptive skewed | 12000/12000 | 3777/8223 | 6096/5904 | 173.96 | 10.594/30.741/208.101 | 2264/2206 | 3.9750 |

| Skewed tenant | Offered / attempted | Initial confirmed | Final confirmed | Unconfirmed | Final confirmation rate |
|---|---:|---:|---:|---:|---:|
| Hot | 9000/9000 | 2851 | 4350 | 4650 | 48.33% |
| Quiet | 3000/3000 | 926 | 1746 | 1254 | 58.20% |

Balanced fixed final counts were 1142, 1128, 1109 and 1168 (36.97–38.93% of each tenant's offers). Balanced adaptive final counts were 1426, 1426, 1399 and 1421 (46.63–47.53%). Each job made 400 initial ingest requests and 800 receipt requests with no receipt throttling; retry requests/non-200 or error results were respectively 391/234, 371/218 and 390/238. Total elapsed seconds were 35.080, 35.389 and 35.043. Database rollbacks, temporary bytes and deadlocks deltas were zero in all three jobs.

The quiet tenant retained admissions, while the skewed profile had a larger sampled queue and markedly higher global p99 than balanced adaptive. These are aggregate HTTP latencies, not per-tenant latency measurements. Different tenant counts and independent runner resources are confounders; the result does not prove a causal improvement, fairness, query/intelligence isolation or a production SLO. Unconfirmed offers are not loss of acknowledged writes. Continue repeated comparisons and concurrent-reader staging tests before changing production settings.

### Verified #285 per-tenant latency repeat

The [successful workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48807772273) tested commit `07d6e0ab5e1c775238ef3bfed80b6c0ac0d5fc6c` on December 11, 2026. All three profiles attempted 12000 events without client drops, initial request errors or receipt throttling; exact durability reconciliation passed.

| Profile | Tenant | Initial requests | Final confirmed events | HTTP p50/p95/p99 (ms) | Scheduled p95 (ms) | Retry requests/errors |
|---|---:|---:|---:|---:|---:|---:|
| fixed | 0 | 100 | 1421 | 9.374/31.303/76.213 | 31.364 | 97/61 |
| fixed | 1 | 100 | 1424 | 9.310/41.569/152.862 | 41.858 | 98/60 |
| fixed | 2 | 100 | 1480 | 9.253/35.285/115.759 | 35.688 | 98/60 |
| fixed | 3 | 100 | 1417 | 9.677/27.672/102.851 | 28.661 | 98/59 |
| adaptive | 0 | 100 | 1219 | 22.404/45.353/74.406 | 46.293 | 98/58 |
| adaptive | 1 | 100 | 1195 | 18.519/43.774/116.654 | 44.740 | 98/57 |
| adaptive | 2 | 100 | 1166 | 20.833/42.101/117.600 | 42.885 | 98/63 |
| adaptive | 3 | 100 | 1211 | 20.128/39.581/59.392 | 40.489 | 99/56 |
| adaptive-skewed | 0 | 300 | 4552 | 17.839/93.240/130.917 | 93.601 | 271/131 |
| adaptive-skewed | 1 | 100 | 1507 | 16.470/82.737/144.684 | 83.819 | 91/42 |

All latency percentiles describe initial requests (including failed attempts if present), not event-level confirmation latency. Each initial request offers 30 events. Fixed balanced confirmed 5742 (152.83/s overall), adaptive balanced 4791 (137.32/s), and adaptive skewed 6059 (170.19/s). Unlike #273 and #283, fixed exceeded adaptive balanced final confirmation in this run. Quiet-tenant p99 was 144.684 ms despite its lower offered rate; hot-tenant p99 was 130.917 ms. These independent runner observations are not controlled hardware comparisons, causal estimates, or production SLOs. No production tuning is justified by this repeat alone.

### Verified #289 sampling-depth comparison

The [successful workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48950125283) on December 12, 2026 tested commit `935a6187a8d7bc00602011f22b410cd352528686`. All four independent disposable jobs attempted 12000 events at nominal 1200 events/s, with zero client drops, initial request errors and receipt throttling. Exact durable reconciliation passed in every job.

| Profile | Sampling depths | Initial confirmed/sampled | Final confirmed/unconfirmed | Confirmed/s overall | HTTP p50/p95/p99 (ms) | Peak pending/oldest (ms) | Retry requests/errors | Total request amplification | Elapsed (s) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| fixed | 50/200 | 3825/8175 | 5089/6911 | 142.30 | 14.586/63.389/139.584 | 1110/2096 | 356/189 | 3.8900 | 35.763 |
| adaptive | 50/200 | 4186/7814 | 5350/6650 | 149.44 | 16.969/35.214/72.373 | 919/1003 | 363/212 | 3.9075 | 35.800 |
| adaptive-skewed | 50/200 | 4260/7740 | 5406/6594 | 154.81 | 18.592/37.804/53.099 | 1170/1148 | 357/203 | 3.8925 | 34.921 |
| adaptive-raised-sampling | 100/500 | 4842/7158 | 7927/4073 | 213.48 | 10.468/21.743/24.710 | 3023/2806 | 320/172 | 3.8000 | 37.132 |

Balanced adaptive baseline per-tenant final counts were 1315, 1342, 1328 and 1365; raised sampling depths produced 1988, 1999, 1953 and 1987. Skewed baseline hot/quiet counts were 4031/9000 and 1375/3000, respectively. Fixed balanced counts were 1277, 1264, 1297 and 1251. All jobs issued 400 initial ingest requests and 800 receipt requests; database rollback, deadlock and temporary-byte deltas were zero.

The raised thresholds confirmed 48.2% more events than the matched configured adaptive baseline (66.06% versus 44.58% of offers), but the sampled peak pending queue rose from 919 to 3023 and oldest age from 1003 to 2806 ms. The raised profile's lower initial HTTP latency is an observation, not proof of causal improvement: independently scheduled CI runners can differ in resources, and initial HTTP latency is not durable confirmation latency. The sampling marker records configured inputs, not a time series of actual sampling decisions. Unconfirmed offers are not loss of acknowledged writes. Repeat the matched experiment under controlled staging conditions, measure queue-age distribution and resource pressure, and validate recovery before adjusting production defaults.

### Verified #292 burst and recovery comparison

The [successful workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48953010776) on December 12, 2026 tested commit `a42317683cb4c74604e28703b18c177c69cdc939`. All five independent disposable profiles passed exact durability reconciliation. The steady adaptive and burst profiles both attempted all 12000 offers, with zero client drops, initial transport/response errors or receipt throttling.

| Profile | Initial confirmed/sampled | Final confirmed/unconfirmed | Confirmed/s overall | HTTP p50/p95/p99 (ms) | Peak pending/oldest (ms) | Retry requests/errors | Total request amplification |
|---|---:|---:|---:|---:|---:|---:|---:|
| Adaptive steady | 4289/7711 | 5339/6661 | 152.73 | 20.000/59.683/112.262 | 1137/1098 | 355/194 | 3.8875 |
| Adaptive burst | 4367/7633 | 6511/5489 | 180.53 | 18.082/33.043/59.415 | 1985/1822 | 365/206 | 3.9125 |
| Adaptive raised sampling (steady) | 4205/7795 | 7330/4670 | 196.55 | 11.475/19.755/21.103 | 3036/2781 | 361/209 | 3.9025 |

| Original offer phase | Offered/attempted | Initial confirmed/sampled | Final confirmed | Initial HTTP p95 (ms) |
|---|---:|---:|---:|---:|
| Preburst (4 s) | 4800/4800 | 1980/2820 | 4071 | 43.231 |
| Burst (1 s) | 2400/2400 | 1085/1315 | 1128 | 31.914 |
| Recovery (5 s) | 4800/4800 | 1302/3498 | 1312 | 26.952 |

The burst run added 2091 confirmations to the preburst cohort during the selective retry pass, versus 43 and 10 for the burst and recovery cohorts. Retries are dispatched in initial result-collection order; phase results identify original scheduled offers, not completion times. The lower final recovery-cohort confirmation rate does not establish that the queue failed to recover during the lower-load interval; it motivates measuring retry pacing/order and wall-clock queue pressure separately. Queue maxima cover the whole experiment. Independent runners, short duration and different pacing prevent causal production capacity or SLO conclusions. Unconfirmed offers are not loss of acknowledged writes. No production settings were changed.

### Verified #294 concurrent fresh-query comparison

The [successful open-loop workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48955652565) on December 12, 2026 tested commit `fee8645b5ee34e157e348586ffcedd3032dec527`. All six disposable profiles passed. The two matched steady adaptive profiles each attempted all 12000 offers, with no client drops, initial transport/response errors or receipt throttling.

| Profile | Initial confirmed/sampled | Final confirmed/unconfirmed | Confirmed/s overall | Ingest HTTP p50/p95/p99 (ms) | Peak pending/oldest (ms) | Retry requests/errors | Ingest + receipt request amplification |
|---|---:|---:|---:|---:|---:|---:|---:|
| Adaptive steady, no readers | 4216/7784 | 5271/6729 | 147.13 | 21.359/54.889/93.033 | 1092/1026 | 361/198 | 3.9025 |
| Adaptive steady, concurrent fresh readers | 3827/8173 | 5145/6855 | 147.00 | 19.141/43.668/79.306 | 996/984 | 387/223 | 3.9675 |

The [concurrent-reader job](https://github.com/arashrasoulzadeh/eye/actions/runs/48955652565/job/150572896501) offered and attempted 40 scoped, fresh administrator queries: all 40 succeeded, none dropped or failed, and 760 rows were returned in total (not necessarily distinct events). Query HTTP p50/p95/p99 were 3.401/5.661/5.917 ms. Returned identities passed the tenant/session and final durable reconciliation checks. Final per-tenant ingestion counts were 1280, 1294, 1289 and 1282, versus 1323, 1331, 1293 and 1324 in the [no-reader job](https://github.com/arashrasoulzadeh/eye/actions/runs/48955652565/job/150572896559). Request amplification in the table excludes the 40 read requests.

The similar overall confirmation rates and lower initial ingestion latency in the reader profile are observations, not proof of no contention or causal improvement: the runners are independent and the bounded query workload is small. Unconfirmed offers are not loss of acknowledged writes. These results do not establish tenant-key query authorization, million-row query capacity, intelligence isolation, sustained staging capacity or production SLOs. No production settings or backlog checkboxes were changed.

### Verified #298 burst retry timing

The [successful open-loop workflow](https://github.com/arashrasoulzadeh/eye/actions/runs/48956982067) on December 12, 2026 tested commit `723782520433a756591f8fd8beb08fe59477f50a`. All six disposable profiles passed. The [burst job](https://github.com/arashrasoulzadeh/eye/actions/runs/48956982067/job/150577174912) attempted all 12000 offers with zero client drops, initial transport/response errors or receipt throttling. Initial confirmations were 3487 and final confirmations were 6227 (172.70/s overall); 5773 offers remained unconfirmed. Initial ingestion HTTP p50/p95/p99 were 8.847/31.163/87.226 ms, sampled peak pending was 2576 and oldest sampled age was 2266 ms.

| Original offer cohort | Initial confirmed | Final confirmed | Added confirmations | Retry requests/events/errors | First/last retry start (ms) |
|---|---:|---:|---:|---:|---:|
| Preburst | 1949 | 4562 | 2613 | 124/2851/0 | 0.020/1099.866 |
| Burst | 247 | 357 | 110 | 80/2153/43 | 1101.572/1237.678 |
| Recovery | 1291 | 1308 | 17 | 160/3509/152 | 1239.511/1375.501 |
| Total | 3487 | 6227 | 2740 | 364/8513/195 | 0.020/1375.501 |

Retry starts are elapsed milliseconds from the selective retry pass start, not from the original offered-load schedule. In this run the three cohorts' start ranges did not overlap. Most added confirmations belonged to the earliest cohort; errors were concentrated in later cohorts. This supports evaluating retry pacing and ordering in matched experiments, but does not establish a causal ordering effect or wall-clock queue recovery. Exact durability reconciliation passed. Unconfirmed offers are not loss of acknowledged writes. No production settings or backlog checkboxes changed.

### Verified #302 and #303 retry-order and dispatch-pacing comparisons

The successful open-loop workflows on December 12, 2026 tested [#302](https://github.com/arashrasoulzadeh/eye/actions/runs/48958475548) at `42953ae7f4491d536f580b6839dc6568436520fd` and [#303](https://github.com/arashrasoulzadeh/eye/actions/runs/48959539207) at `4c53b261589f24fb3a3e293d0afb61fade5aecc6`. All seven and eight respective matrix jobs passed exact durability reconciliation. The five burst observations below each attempted all 12000 offers, with no client drops, initial transport/response errors or receipt throttling.

| Run | Retry dispatch | Initial confirmed | Final confirmed | Confirmed/s overall | Retry requests/errors | Retry pass (ms) | Peak pending/oldest (ms) |
|---|---|---:|---:|---:|---:|---:|---:|
| #302 | Completion | 3600 | 4816 | 138.29 | 358/208 | — | 1170/1150 |
| #302 | Newest-first | 4170 | 6951 | 193.73 | 372/218 | — | 2701/2163 |
| #303 | Completion | 3572 | 6800 | 187.94 | 359/207 | 1064.402 | 2963/2990 |
| #303 | Newest-first | 4166 | 5511 | 155.58 | 369/216 | 1075.890 | 1098/1008 |
| #303 | Completion, 20 ms gap | 3731 | 6820 | 169.09 | 355/0 | 7290.837 | 1140/1120 |

| Run | Retry dispatch | Preburst additions/errors | Burst additions/errors | Recovery additions/errors |
|---|---|---:|---:|---:|
| #302 | Completion | 1143 / 0 | 62 / 56 | 11 / 152 |
| #302 | Newest-first | 13 / 126 | 7 / 77 | 2761 / 15 |
| #303 | Completion | 2722 / 0 | 495 / 53 | 11 / 154 |
| #303 | Newest-first | 18 / 121 | 5 / 75 | 1322 / 20 |
| #303 | Paced completion | 1459 / 0 | 488 / 0 | 1142 / 0 |

The #302 newest-first job shifted additions toward the recovery cohort, but the #303 repeat reversed the overall confirmation advantage of newest-first. In #303, completion-order pacing at 20 ms reduced observed retry request errors from 207 to zero and sampled peak pending from 2963 to 1140, while the retry pass took 7290.837 ms rather than 1064.402 ms. Final confirmations were close (6820 versus 6800), and overall confirmed/s was lower with pacing. Actual retry start ranges for paced preburst, burst and recovery were 0.020–2342.039, 2362.272–3979.290 and 3999.990–7263.447 ms from retry pass start. In the unpaced baseline they were 0.017–742.515, 751.051–933.189 and 934.165–1053.131 ms. Zero retry request errors do not imply acceptance of every retried event; sampled events may remain unconfirmed. Queue maxima cover the entire experiment.

The selected retry batches differ between independent runners because initial admission outcomes differ. These results are not controlled causal estimates, a production SLO or evidence of complete recovery during the original low-load phase. Original offer cohorts are not completion times. Unconfirmed offers are not loss of acknowledged writes. Repeat on controlled staging resources before changing retry policy; no production defaults were changed.

## Production performance verification

Run authenticated ingestion and representative analytics queries against an isolated staging deployment with the same PostgreSQL/TimescaleDB version, indexes and configuration as production. Use synthetic or approved sanitized events; never load-test the production database without an approved plan.

Record the commit, image digests, hardware, dataset size, tenant distribution, event rate, concurrent readers, cache state, request success rate, p50/p95/p99 latency, CPU, RSS, database connections and queue depth. Compare cold and warm runs with the last known release. Verify tenant isolation and exact aggregate counts against a known fixture.

No throughput, latency or coverage target is considered achieved without measurements from that deployment. SQLite benchmark results alone do not establish production readiness.

### Verified drain-floor and selective-retry CI profiles

The following values come from the successful PostgreSQL Integration runs of [#68](https://github.com/arashrasoulzadeh/eye/actions/runs/46763868973), [#70](https://github.com/arashrasoulzadeh/eye/actions/runs/46838516691) and [#73](https://github.com/arashrasoulzadeh/eye/actions/runs/46850547509), using disposable PostgreSQL replica-failover fixtures.

| PR / nominal offered events/s | Drain floor / adaptive cap | Mode | Confirmed events/s | Batch p95 (ms) | Retries | Sampled peak queue | Drain tail (ms) |
|---|---|---|---:|---:|---:|---:|---:|
| #68 / 320 | 50 / off | full_db | 65.1 | 1625 | 406 | 292 | 3430 |
| #68 / 320 | 500 / off | full_db | 190.8 | 481 | 66 | 303 | 811 |
| #70 / 400 | 500 / off | full_db | 209.9 | 964 | 330 | 380 | 809 |
| #70 / 400 | 500 / 1000 | full_db | 209.5 | 1057 | 334 | 381 | 814 |
| #73 / 400 | 500 / off | full_http | 221.6 | 990 | 305 | 385 | 1012 |
| #73 / 400 | 500 / off | selective_http | 211.2 | 992 | 334 | 381 | 208 |

Correction for #68: the sampled peak pending count in the 320/s floor-50 run was 292; the matched floor-500 run was 303. The floor-500 run reduced sampled oldest pending age from 5396 ms to 976 ms, rather than reducing sampled peak depth. #68 persisted all 804 events and receipts; #70 and #73 persisted all 4004 events and receipts for their 400/s profiles, with zero pending events.

For #73, the full versus selective HTTP modes attempted 7050 versus 5996 events, including 3050 versus 1996 extra attempts. Known-admitted retransmissions fell from 1561 to zero. Combined ingest and receipt request-body bytes fell from 1694868 to 1476432 (12.9%); receipt requests were 356 versus 334. Selective mode did not increase measured confirmed throughput in this run.

Each mode used four producers and batches of ten; the 320/s profiles had 20 rounds and the 400/s profiles 100 rounds. The nominal offered rate is pacing before waiting for admission/retry work; this is a finite **closed-loop CI** workload, not an independently paced production load test. Confirmed rate excludes the four seed events and divides workload events by admission elapsed time; batch p95 includes retry and reconciliation time. Sampled peak is a lower bound. Extra attempts are not necessarily duplicates and body bytes are not TCP traffic. Survivor-only sampled counters omit the killed replica. Use the original run logs and artifacts for reproducing comparisons; do not infer an SLA, change production defaults, or claim a causal effect from a single pair of runs.

## Verified SDK queue coordination review

The merged code and passing CI through PR #190 cover enqueue-time JSON snapshots, same-owner flush exclusion or serialization, and retry-order regressions across the eight supported SDKs. Evidence: Go (#85, #177, #185), Web (#124, #127, #171), Node (#171, #188), Python (#177, #183), Android (#177, #187), Swift (#177, #184), Flutter (#177, #186), and React Native (#171, #177, #189). Python replay regressions run under unittest discovery. Android's in-memory snapshot regression exercises the shared pure JVM helper; durable flush-overlap coverage is separate. The browser normalizes dimensions to strings; Python uses its owning event loop/thread. Queue bounds may evict older events, and legacy whole-batch acknowledgement is not selective receipt confirmation. This closes the specific immutability/retry-order/flush-concurrency review, not a guarantee of physical-device background execution, multiple writers/processes, power-loss durability, or exactly-once delivery. The broader receipt-aware compatibility review is recorded below.

### Real API SDK erasure regression

The shared restart verifier for all eight SDKs extends the receipt-expiry fixture with a fresh receipt in each SDK session. Tenant ingest credentials must not authorize administrative erasure. An authorized erasure must delete the session, its raw events and active receipt, remove fresh query visibility, and reject replay and receipt lookup for the deleted session. An unrelated foreign-tenant event and receipt must survive. Direct SQLite verification is restricted to the disposable CI database. This is not a guarantee of backup deletion, historical aggregate reconstruction, or deletion on a user's device.

On the database-backed server, ordinary event queries verify the durable erasure revision on the primary database before using cached rows. Requests starting after a committed erasure do not reuse earlier cached history; failed verification returns an error instead of cached data. A concurrent read already started before erasure may still return its previous snapshot. Revision checks use the existing bounded read budget, and guarded reads do not join an earlier singleflight query; measure the additional read cost in staging. The real SDK erasure verifier now covers normal cached queries as well as fresh reads. Embedded QueryService callers must explicitly enable VerifyErasureRevision after migrating the revision table.

## Verified eight-SDK receipt wire-contract review

All eight supported SDKs have an opt-in receipt-aware path (or a separate durable client that uses it). The shared contract is single-session chunks of at most 100 events, exact whole-chunk acceptance or validated receipt membership, retention of unresolved original IDs and JSON content, bounded queue eviction, and respecting transient Retry-After advisories before later admissions. Lookup errors are not empty successful membership results. Receipt confirmation is admission, not materialization or permanent retention.

| SDK | Restart-capable storage exercised by real API fixture | Retry and timeout scope |
|---|---|---|
| Go | DurableClient file queue | Optional bounded retries, chunk deadline and context cancellation |
| Web | DurableEyeClient IndexedDB / Web Locks in Chromium | Optional bounded retries, chunk deadline and AbortSignal |
| Node | File queue | One attempt per chunk by default, abort budget, scheduled replay |
| Python | SQLite | Caller/owning-loop replay; socket timeouts, not a total chunk deadline |
| Android | DurableEyeClient file queue, JVM fixture | Caller/worker replay; blocking connect/read timeouts |
| Swift | DurableEyeClient file queue, macOS fixture | Caller/worker replay; per-request wait limit |
| Flutter | File queue, Dart fixture | Caller/timer replay; custom transport has no total deadline guarantee |
| React Native | Injected file-backed storage in Node fixture | Optional bounded jittered retries and transport-dependent cancellation |

All eight durable paths retain observed Retry-After deadlines across reopening. The separate in-memory Go, Web, Android and Swift receipt paths retain advisories within the instance only. Platform-specific retry and timeout differences are documented; identical native cancellation or storage semantics are not required by the wire contract. Memory-only paths do not promise restart persistence. The default legacy acknowledgement mode is not the receipt contract.

Verified merged evidence: #165/#169 (eight-SDK restart and expiry), #177/#183–#189 (snapshot and replay coordination), #194/#195 (mobile memory Retry-After), #203/#204 (session cache scope), #206 (Node late responses), #207/#208 (real API erasure and payload fidelity), #211 (cached-query erasure), #216/#217 (mobile session creation). The shared verifier `tests/sdk-e2e/verify-restarts.py` checks materialized IDs, tenant/session isolation, event names, timestamps, payload/dimensions, receipt expiry, replay deduplication and erasure. The per-SDK restart fixtures inject partial admission and post-commit response loss; they verify that only the unresolved original event is replayed. Both [SDK Receipt E2E](https://github.com/arashrasoulzadeh/eye/actions/runs/47785953586) and [Mobile SDK Receipt E2E](https://github.com/arashrasoulzadeh/eye/actions/runs/47785953446) passed on #213; the subsequent mobile coordination PRs also passed their SDK and mobile E2E workflows.

This completes the cross-SDK receipt behavior review and alignment checklist, not a guarantee of native-device background delivery, arbitrary transport cancellation, cross-process queue locking, power-loss durability, exactly-once delivery, or production performance. Receipt expiry can make an already-admitted event unconfirmable. Local queue clearing is not server erasure. Continue testing new releases against these shared fixtures; deployment, privacy and capacity verification remain independent backlog items.

### Encrypted TimescaleDB restore fixture

PostgreSQL Restore Drill exercises both legacy restore and the combined exported-snapshot/age-encrypted reconciliation path with a real TimescaleDB hypertable and matching extension version. Synthetic pending events, receipts, quota ownership and materialized monthly usage are included in totals and representative fingerprints. Source changes after backup must not change restored values. The test verifies disposable database cleanup and allowlisted timing summary. This is a local CI fixture, not evidence of independent storage or production RTO/RPO.


#### Check restore evidence freshness

The read-only `deploy/backup/restore-health-check.py` command validates the existing version-1 `restore-health.json` artifact against operator-defined budgets. Obtain the artifact from the latest successful **actual restore-drill job**, not the synthetic PR fixture, and obtain the completion timestamp of that exact trusted successful run. Do not substitute the download or file modification time. Check the latest scheduled run's conclusion separately; an older successful artifact does not hide a newer failure or missing scheduled run.

For example, after setting `COMPLETED_AT` to that trusted timezone-aware ISO 8601 timestamp:

```bash
python3 deploy/backup/restore-health-check.py restore-health.json \
  --completed-at "$COMPLETED_AT" \
  --max-evidence-age-seconds 3024000 \
  --max-snapshot-age-seconds 172800 \
  --max-restore-elapsed-seconds 1800
```

These example budgets are 35 days for monthly drill evidence, 48 hours for the snapshot age observed at verification, and 30 minutes for the measured restore/verification interval; choose them according to the actual operating objectives. The checker returns allowlisted JSON and exit status 0 only for a valid, reconciled, sufficiently recent record within all budgets. Missing, malformed, duplicate, oversized, future-dated, negative-timing or over-budget evidence fails closed with a generic diagnostic and no record contents. Integrate the exit status into an operator-owned monitoring job; no scheduler, scraper, credentials, database connection, or production alert is installed by this change. The supplied timestamp and artifact provenance must be trusted, and passing is not an RTO/RPO guarantee.


### Exact tracked-tree secret audit

The repository audit reads committed HEAD blob bytes directly, rather than a Git archive that may omit or substitute files through attributes. It excludes untracked local files, does not follow symlinks, and fails closed on unsupported nested repositories. Weekly scheduled runs additionally scan all fetched refs; PR and push checks retain reachable HEAD history coverage. A successful scan covers detectable patterns in the inspected scope, not every possible credential or deployed secret. Verify actual scheduled-run evidence separately.

### Scheduled performance profiles

The [Performance Profiles workflow](https://github.com/arashrasoulzadeh/eye/blob/main/.github/workflows/performance-profiles.yml) runs nightly and on manual dispatch. Repeated capacity, failover and quota profiles, Go benchmarks and coverage are measured there. Release validation retains PostgreSQL correctness, baseline sustained ingestion, receipt cleanup and replica failover.
