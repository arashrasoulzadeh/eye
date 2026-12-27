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
