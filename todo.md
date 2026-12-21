# Eye — TODO

Single canonical backlog, reconciled against main on 2026-12-21, including merged PRs #344 and #345, the historical [PLAN.md](PLAN.md), retired [phases.md](phases.md), source inventory and current API/deployment documentation. Completed implementations are not tasks; remaining validation is explicitly identified. Priorities are proposed, not release dates. Follow [AGENTS.md](AGENTS.md): verify behavior, use TDD, run required checks, commit/push, merge only after validation, and remove completed checkboxes. Do not maintain parallel backlogs.

## P0

- [ ] Verify production backup publication, independent object storage, scheduled isolated restore drills and evidence monitoring; reconcile events, pending queue, receipts and quotas and record actual RPO/RTO.
- [ ] Execute production-like redundant proxy and database failover acceptance procedures; verify reconnect, discovery, retry/durability and recovery without assuming transparent TCP migration.
- [ ] Verify deployed TLS, secrets, key rotation, audit attribution, tenant authorization and database role boundaries; remediate confirmed exposures and reduce shared privileged access where feasible.
- [ ] Validate external migrations, scoped pools, readiness, runtime grants, schema enforcement, mixed-version restrictions and rollback against deployed configuration; reconcile stale documentation.
- [ ] Verify privacy policy and SDK defaults across platforms, including identifiers, IP/UA, URL/title and automatic tracking; test erasure across raw, derived, exported and archived data, and close confirmed gaps.

## P1

- [ ] Run sustained staging workloads at 1,000+ offered events/s with independently paced multi-tenant producers; record confirmed throughput, loss, p50/p95/p99, retries, queue age, DB resources and exact durable totals.
- [ ] Establish measured production SLOs and capacity targets; repeat fixed/adaptive drain and selective retry comparisons before changing defaults.
- [ ] Run multi-hour soak, burst and fault-injection tests with receipt cleanup, retention, quotas, intelligence and concurrent queries.
- [ ] Benchmark queries, dimensions, cohorts, funnels, aggregates and page-view grouping on millions of events; optimize indexes, cache invalidation and query plans based on evidence.
- [ ] Validate materialized monthly quota accounting under large tenants, contention, concurrent drains, legacy replay and upgrades; verify all write paths and reconciliation.
- [ ] Evaluate cluster-wide tenant/per-IP rate enforcement; verify replica coordination and failure behavior without confusing durable quotas with request rate limits.
- [ ] Verify noisy-neighbor isolation across ingestion, drain, query, intelligence and connection pools.
- [ ] Tune adaptive sampling and retry pressure using measured queue age/depth and admission capacity; preserve explicit load shedding and durability semantics.
- [ ] Validate existing experimental Helm queue autoscaling under realistic workloads, including safe scale-in, resource limits and shared DB bottlenecks.
- [ ] Verify production monitoring coverage and alert thresholds for SDK delivery, receipts, retry amplification, backlog age, restore evidence and user-facing SLOs; close measured gaps.
- [ ] Validate tenant retention, compression, cold archival to S3-compatible storage, retrieval and deletion guarantees; implement missing lifecycle controls only after verification.
- [ ] Evaluate tenant/time partitioning and high-cardinality dimension controls with representative data; preserve accurate segmentation.
- [ ] Verify tenant-scoped query credentials, optional mTLS, key rotation/audit and SDK distribution/bundle budgets; close confirmed gaps.
- [ ] Finish page-by-page minimal admin cleanup: simplify navigation and duplicate controls, standardize tables, filters, empty/loading/error states and responsive layouts without removing useful functionality; verify all routes, dark mode, keyboard access, Persian/English and RTL with visual and functional regression tests.
- [ ] Verify Top Page Views end-to-end with real SDK payloads, privacy settings, tenant/time scopes and partial-result behavior; ensure labels are localized and grouping/count semantics are documented.

## P2

- [ ] Extend Top Page Views with drill-down from smart groups to exact paths, distinct identified users and sessions, and explicit route templates or conservative dynamic-slug grouping; test accuracy and cardinality.
- [ ] Extend existing calculated metrics, advanced cohort rules and report filters where current contracts fall short; avoid duplicating implemented analytics.
- [ ] Evaluate customizable dashboards and tenant-scoped saved report sharing against existing questions, graphs and dashboard functionality; implement missing capabilities.
- [ ] Extend existing scheduled calculated-metric reports, CSV/JSON exports and PostgreSQL warehouse delivery only for unmet scheduling, format, destination, authorization, retry or retention needs.
- [ ] Improve onboarding, SDK integration guides and setup diagnostics; maintain Persian/English parity.
- [ ] Expand existing restricted Ask Analytics grammar with validated tenant-scoped queries and transparent metric definitions; keep unsupported requests explicit.
- [ ] Extend anomaly evidence with explainable root-cause suggestions, uncertainty and evidence links; distinguish correlation from causation.
- [ ] Evaluate predictive churn/retention models against held-out data and existing inference models before release.
- [ ] Improve automated insights and existing model evaluation, drift monitoring, promotion/rollback and training-data privacy where measured gaps remain.
- [ ] Evaluate notification integrations against existing webhook, retry, dead-letter and SMTP support; add missing Slack/Teams or email workflows and delivery tests.
- [ ] Audit existing Web, Go, Node, Python, Android, Swift, Flutter and React Native SDK parity, packaging and release automation; prioritize verified gaps rather than duplicate SDKs.

## P3

- [ ] Evaluate optional external streaming infrastructure and partitioning against the durable PostgreSQL queue; adopt Kafka/Redpanda or another broker only with measured justification.
- [ ] Reassess the historical >100k events/s aspiration after staged capacity milestones; document feasible architecture and cost before committing.
- [ ] Decide whether SaaS, self-service onboarding and commercial billing belong in scope given the historical internal-tool constraint; only if approved, add cumulative billing metering distinct from storage quotas, subscriptions and plan enforcement.
- [ ] Assess existing OIDC and roles against actual enterprise needs; implement missing SAML SSO, SCIM, fine-grained RBAC and audit export controls only with scope approval.
- [ ] Evaluate configurable data residency and regional deployments against the single-region design; implement only with approved operational/privacy requirements.
