# Eye — remaining work

Canonical actionable backlog. Completed items are omitted; implementation history is in merged PRs and Git history. Reconciled against main through PR #74 (December 2, 2026), the historical PLAN.md, the completed phases.md checklist, documented limitations, and the proposed roadmap. Priorities are proposed, not release dates or guarantees.

Use TDD and the repository rules in [AGENTS.md](AGENTS.md) and [phases.md](phases.md). Before implementing, verify current behavior and avoid duplicating existing functionality. For each task, add appropriate tests, run required checks, commit and push, merge only when validated, then remove the completed checkbox. Keep confirmed gaps distinct from proposed enhancements and design decisions.

## P0 — SDK delivery reliability

- [ ] Add opt-in receipt-aware flush to the TypeScript Web SDK and CDN wrapper, preserving unresolved IDs/content and legacy defaults; test partial admission, ambiguous transport errors, unavailable/malformed receipt responses, bounds and overlapping flushes.
- [ ] Add bounded exponential backoff with jitter, cancellation, retry budgets and Retry-After handling for receipt-aware Go and Web SDKs; distinguish permanent errors and transient failures.
- [ ] Add opt-in durable offline event storage (IndexedDB for web; appropriate bounded storage for native/server clients), with restart/reconnect replay, quota and expiry, explicit data deletion and unchanged event identities.
- [ ] Verify and align receipt-aware behavior across existing Go, Web, Node, Python, Android, Swift, Flutter and React Native SDKs; implement only missing capabilities and use shared wire-contract tests.
- [ ] Add cross-SDK end-to-end tests against the actual API server for partial admission, disconnects, process/page restarts, receipt expiry and tenant/session isolation; document best-effort delivery and buffer eviction.
- [ ] Review client payload immutability, retry ordering and flush concurrency; add regression tests for mutation after enqueue and simultaneous scheduled/manual flushes.

## P0 — Deployment, security and recovery

- [ ] Validate actual PostgreSQL primary loss and standby promotion (not merely restart of one container); exercise reconnect, durable receipt consistency, queue recovery and exact quota/aggregate totals.
- [ ] Enable and verify existing scheduled PostgreSQL backup/restore drills with isolated targets and independent object storage; add representative data reconciliation and measured recovery time/point objectives, including pending events, receipts and quota state.
- [ ] Validate Kubernetes/Helm multi-replica deployment with external PostgreSQL, separate runtime/ingest credentials, gRPC service exposure, readiness, rolling updates, graceful shutdown, pod disruption and replacement discovery.
- [ ] Validate redundant load-balancer failover and production service discovery; test loss of an active proxy without relying on transparent migration of existing TCP streams.
- [ ] Add durable live-event/counter delivery and explicit reconnect/resume semantics across replicas where needed; existing query-stream checkpoints do not guarantee durable live notifications.
- [ ] Investigate scoped-role permission failures in global intelligence dirty-session queue initialization observed during PostgreSQL integration; move required DDL into migrations if confirmed and test least-privilege inference.
- [ ] Reconcile documentation and deployed configuration for tenant scopes, migration mode, readiness, credential roles and production storage; test upgrades and rollback with mixed-version restrictions.
- [ ] Review privacy defaults for identifiers, IP/user-agent collection, pseudonymization, erasure, retention and SDK automatic tracking; implement missing configurable controls and verify end-to-end deletion.
- [ ] Audit repository and deployment secret handling, TLS, key rotation and authorization boundaries; verify no real secrets are tracked, and remediate any confirmed exposure without reproducing secret values.
- [ ] Resolve obsolete open PR #26 by comparing its readiness/header protections with current main and closing or salvaging only genuinely missing changes.

## P1 — Measured scalability and operational quality

- [ ] Run sustained staging workloads at 1,000+ offered events/s with independently paced producers, representative payloads, and multiple tenants; record confirmed throughput, loss, p50/p95/p99, retry counts, queue age, DB resource use and exact durability totals.
- [ ] Establish production SLOs and capacity targets from representative staging results; repeat fixed versus adaptive drain and selective retry experiments with multiple runs before changing production defaults.
- [ ] Add multi-hour soak/endurance and burst tests, including retention, receipt cleanup, quota updates, intelligence jobs and concurrent queries.
- [ ] Benchmark query, dimension, cohort, funnel and aggregate performance on millions of events; optimize indexes, cache invalidation and query plans only where measured.
- [ ] Profile large-tenant quota scans, materialized accounting, queue pressure and lock contention during admission/drain/cleanup; validate all write paths including legacy replay and upgrade behavior.
- [ ] Evaluate and implement cluster-wide rate enforcement where needed (tenant and per-IP policy, replica coordination and failure behavior); existing per-process tenant limits and durable quotas are not global request limits.
- [ ] Verify noisy-neighbor isolation across ingestion, drain, query, intelligence and connection pools, including one hot tenant and skewed workloads.
- [ ] Tune adaptive sampling and retry pressure using measured queue age/depth, admission capacity and rejection reasons; preserve explicit load shedding and durability semantics.
- [ ] Add bounded queue-pressure-driven horizontal autoscaling with safe scale-in, resource limits and documented thresholds; validate shared DB bottlenecks before increasing replica count.
- [ ] Extend existing Prometheus/Grafana/alerting with SDK delivery, receipt lookup, retry amplification, backlog age, restore-drill health and user-facing SLOs where gaps remain.
- [ ] Update deployment and testing guides with verified drain-floor, sustained failover and selective-retry measurements (PRs #68, #70, #73); distinguish CI results from production capacity claims.
- [ ] Validate optional external stream infrastructure and partitioning against current durable PostgreSQL queue; adopt Kafka/Redpanda or another broker only if workload and operational evidence justify it.

## P1 — Historical design goals requiring verification or a decision

- [ ] Reconcile PLAN.md's conflicting E2E-encryption versus TLS/plaintext analytics goals; choose and document a threat model and query-compatible encryption policy before implementing any missing cryptographic features.
- [ ] Review existing schema enforcement against proposed strict schema registry/version compatibility; add missing contract tests and migration policies rather than imposing incompatible defaults.
- [ ] Evaluate per-tenant retention, compression, cold archival to S3-compatible storage, retrieval and deletion guarantees; implement or validate missing lifecycle capabilities.
- [ ] Evaluate proposed tenant/time partitioning and high-cardinality dimension controls using real workload measurements; preserve accurate segmentation semantics.
- [ ] Verify tenant-scoped query credentials, optional mTLS, key rotation/audit, and SDK package distribution/bundle-size targets; implement missing controls only after compatibility review.
- [ ] Reassess the historical >100k events/s aspiration after staged capacity milestones; document a feasible architecture and cost model before committing to that target.

## P2 — Analytics and product improvements (proposed)

- [ ] Add richer user journey/path exploration on top of existing sessions, users and funnels, with branching paths and drop-off analysis.
- [ ] Extend existing cohorts, segmentation and reports with reusable calculated metrics and advanced filters; avoid duplicating current funnel/retention functionality.
- [ ] Verify saved analytics view update/delete route reachability (documented mux subpath concern); fix and add API/UI regression tests if missing.
- [ ] Add customizable dashboards and saved report sharing with tenant-scoped access controls where not already implemented.
- [ ] Add scheduled reports and exports (CSV/JSON and warehouse destinations), with tenant authorization, retry handling and retention.
- [ ] Improve full-text event search where needed, using bounded queries and tenant isolation.
- [ ] Improve product onboarding, SDK integration guides and setup diagnostics; maintain Persian/English parity.
- [ ] Add accessibility, responsive layouts and localization regression checks for new and existing admin workflows.

## P2 — Intelligence enhancements (proposed)

- [ ] Add natural-language analytics with validated tenant-scoped queries and transparent metric definitions.
- [ ] Extend existing anomaly detection and intelligence with explainable root-cause suggestions, confidence and evidence links.
- [ ] Evaluate predictive churn/retention models against held-out data, existing buyer/inference models and measurable quality thresholds before release.
- [ ] Add actionable automated insights and model-quality/drift monitoring improvements where missing, with human review and clear uncertainty.
- [ ] Improve model evaluation, rollout, rollback and training-data privacy verification; reuse existing offline registry and inference infrastructure.

## P2 — Integrations, SaaS and enterprise (proposed; scope approval required)

- [ ] Review historical internal-tool/no-billing constraint before pursuing SaaS; decide whether subscriptions, self-service onboarding and commercial plan metering belong in scope.
- [ ] If SaaS is approved, implement subscriptions/billing, cumulative usage metering distinct from current-storage quotas, plan enforcement and customer usage views.
- [ ] Extend existing webhook notifications with Slack/Teams and email integrations where needed; add delivery tests, credential isolation and dead-letter monitoring.
- [ ] Assess existing SDKs and prioritize genuinely missing language integrations, packaging and release automation.
- [ ] Assess current OIDC/role support and implement missing enterprise SAML SSO, SCIM provisioning, fine-grained RBAC and audit export controls according to customer needs.
- [ ] Evaluate configurable data residency and region-specific deployments against the original single-region design; implement only with approved operational/privacy requirements.
