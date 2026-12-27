# Local performance baseline

Measured on 2026-12-26 against main 705fff09, Linux amd64, AMD EPYC 9V74.
Each result is the median of five single-iteration SQLite benchmark runs.
Fixtures contain 10,000 events for dimension and page-view reports. Queue
benchmarks use their own listed batch sizes. These measurements do not
establish PostgreSQL capacity, sustained ingestion, or production SLOs.

Run from the repository root with Go 1.26:

```bash
go test ./internal/service -run '^$' \
  -bench 'Benchmark(PageViewReport|DimensionSummary|IngestQueueDrain|IngestQueueEnqueue)$' \
  -benchtime=1x -count=5 -benchmem
```

| Benchmark | Median ms/op | Median bytes/op | Median allocs/op |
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

For sustained PostgreSQL ingestion and quota tests, use the existing
`open-loop-ingestion` and `performance-profiles` workflows on an isolated
environment. Record offered and committed rates, loss, tail latency, queue
age, retries and database resources before tuning defaults. Run multi-hour
soak and failover tests separately. Recheck with representative data and
concurrent queries before interpreting differences.

## Page-view grouping cache experiment

A single local SQLite run on AMD EPYC 9V74 used repeated dimensions across
100 paths, 1,000 users and 2,000 sessions. At 100,000 events the stream
benchmark measured 1,746 ms before the request-local cache and 448 ms after.
The legacy scan measured 1,485 ms in the latter run. At 1,000,000 events the
cached stream measured 5,139 ms and 388 MB allocated per operation. The
legacy scan exceeded the service's eight-second deadline. These single-run
measurements are sensitive to load and repeated dimensions and do not
establish PostgreSQL capacity or production SLOs.

Set `EYE_BENCH_PAGE_VIEWS=1000000` to seed a larger fixture in bounded
batches. The default remains 10,000 events. The legacy benchmark reports
a skip if its query deadline is exceeded.

A second one-million-event run during concurrent builds measured 7,952 ms
for the stream, close to the eight-second deadline. The legacy scan was
skipped after exceeding that deadline. The result is sensitive to contention;
measure headroom on the target database before relying on this scale.

## Analytics scale and funnel streaming

On 2026-12-27, a single local SQLite run on AMD EPYC 9V74 used one million
events, three ordered event names, 333,333 sessions and 10,000 users. The
dimension scan, cohort preview, funnel and raw aggregate count took 1,307,
568, 2,639 and 182 ms respectively. The funnel previously loaded full event
records and took 10,964 ms with 2,446,085,824 bytes allocated per operation.
Streaming three columns reduced this run to 151,915,320 bytes allocated.
These are allocation totals, not peak resident memory. Results vary with
hardware, cardinality, database engine and concurrent load.

```bash
EYE_BENCH_ANALYTICS_EVENTS=1000000 go test ./internal/service -run '^$' \
  -bench '^BenchmarkAnalyticsScale$' -benchtime=1x -count=1
```

The benchmark defaults to 100,000 events and caps the fixture at one million.
It checks result counts as well as timing. The aggregate count is a raw-event
count, not a materialized refresh. Run PostgreSQL staging workloads and
multi-hour soak tests before setting production targets.
