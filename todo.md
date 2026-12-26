# Eye — TODO

Single canonical backlog, reconciled against main on 2026-12-21, including merged PRs #344 and #345, the historical [PLAN.md](PLAN.md), retired [phases.md](phases.md), source inventory and current API/deployment documentation. Completed implementations are not tasks; remaining validation is explicitly identified. Priorities are proposed, not release dates. Follow [AGENTS.md](AGENTS.md): verify behavior, use TDD, run required checks, commit/push, merge only after validation, and remove completed checkboxes. Do not maintain parallel backlogs.

### Admin update — 2026-12-26

The dashboard now supports a 12-column draggable and resizable grid, a searchable preview picker, widget editing, and fixed or inherited time ranges for custom queries. Preset widgets can be converted to editable read-only queries. Query Explorer requires a selected tenant. The shared top bar provides page help, Live Stream uses the events table, and Intelligence has separate investigation, training, model, quality and journey tabs. Retention refresh clears stale errors. Local unit, build, Go and targeted browser checks cover these changes. The remaining items below retain production-data and accessibility validation.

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
- [ ] Verify Top Page Views end-to-end with real SDK payloads, privacy settings, tenant/time scopes and partial-result behavior; ensure labels are localized and grouping/count semantics are documented.

Recent changes add bounded page-view drill-down and distinct counts, broader restricted Ask Analytics questions, and a single verified image publishing path with cached builds and release creation after publication. Local tests pass. Production payload validation, route templates and actual CI timing remain to be verified.

## P2

- [ ] Add explicit route templates or conservative dynamic-slug grouping to Top Page Views; smart-to-exact drill-down and distinct counts are implemented. Verify accuracy and cardinality with representative data.
- [ ] Extend existing calculated metrics, advanced cohort rules and report filters where current contracts fall short; avoid duplicating implemented analytics.
- [ ] Evaluate tenant-scoped saved report sharing and authorization against existing questions, graphs and customizable dashboards; implement verified missing capabilities.
- [ ] Extend existing scheduled calculated-metric reports, CSV/JSON exports and PostgreSQL warehouse delivery only for unmet scheduling, format, destination, authorization, retry or retention needs.
- [ ] Improve onboarding, SDK integration guides and setup diagnostics; maintain Persian/English parity.
- [ ] Extend restricted Ask Analytics beyond event, session and identified-user counts as validated metrics become available. Scope-wide and event-filtered counts are implemented; keep unsupported requests explicit.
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

## Admin UI, UX and workflow improvements

Review date 2026-12-26. Findings are based on the current route components and their shared controls. These are proposed improvements and verification tasks. Route names refer to `admin/src/app`, with authenticated routes under `(dashboard)`. The route coverage includes detail clients and legacy redirects. Validate behavior with populated data and different permissions before marking work complete.

Completed in the latest admin update: shared UI primitives consolidated in DesignSystem.tsx, confirmation dialogs using the shared dialog, searchable shared selectors, grouped editable widget templates, live arrival highlighting, query result stale warnings, and retention percentage formatting and table descriptions. Remaining verification is tracked below.

### Shared design and interaction

- [ ] Extend the shared filter bar and searchable selectors beyond Events and Live Stream. Events now supports URL-backed event, session and content filters, active chips and clear-all. Preserve free-text entry for genuinely new values.
- [ ] Standardize editing dialogs and pending-state behavior. Shared confirmation dialogs now cover browser-prompt actions with focus return and Escape; add page-level destructive-action tests.
- [ ] Extend shared loading, empty, missing-scope, stale-data and error/retry states. Keep an empty result distinct from a failed request.
- [ ] Extend DataTable where needed for accessible sorting, server pagination, filtering, row actions and consistent density. Clear-filter and portal row details are implemented. Check each endpoint's actual capabilities.
- [ ] Share metric formatting, comparisons, scope and unavailable states between dashboard widgets and other metric cards.
- [ ] Share chart panel sizing, units, legends, tooltips, textual summaries and no-data states.
- [ ] Extend the shared event detail dialog and reusable payload, timeline and editor patterns to remaining compatible views.
- [ ] Audit remaining hard-coded admin strings, dates, number formatting and RTL behavior, including dialogs and detail routes.
- [ ] Verify all page-specific workflows and permission states against populated data, with keyboard, light/dark, Persian/English and narrow-screen checks.
- [ ] Manually inspect contrast, chart legibility and detail layouts with populated data. Compare production bundle sizes against a recorded baseline.
- [ ] Review custom dashboard SQL queries and chart rendering against a populated production-like dataset, including empty, truncated and invalid results.

### Entry and dashboard

- [ ] `/` and `/login` — Verify the login redirect and expired-session return path. Check invalid-key recovery and keyboard focus with SSO enabled and disabled.
- [ ] `/dashboard` — Verify touch and keyboard grid placement, resize, duplicate/remove, unsaved edits and revision conflicts on narrow screens and populated dashboards.
- [ ] `/dashboard` — Validate custom queries and chart column mappings with populated scoped events, including invalid results, fixed ranges and multiple dashboards. Improve mapping diagnostics where needed.

### Analysis

- [ ] `/analytics` — Review report density with populated data. Prioritize the trend and key metrics, progressively disclose breakdowns and suggestions, and verify settings, mappings and export preserve report scope.
- [ ] `/query` — Collapse initially open SQL examples after first use; distinguish history, schema and suggestions. Verify time-scope wording, stale results and keyboard execution.
- [ ] `/dimensions` — Reduce the number of simultaneously open discovery panels. Keep grouping, filters and display options near the result they affect; verify comparisons and drill-down after scope changes.
- [ ] `/analytics/funnel` — Make the selected tenant and ordered stages explicit before running or pinning. Test reorder, duplicate stages, invalid pins and unsaved edits.
- [ ] `/analytics/journeys` — Make path navigation and reset easy to discover. Verify truncated branches, empty paths and refresh when the tenant or time range changes.
- [ ] `/analytics/calculated-metrics` — Put formula validation next to the definition, distinguish preview from saved metrics, and verify editing or deleting a definition used by a report.
- [ ] `/analytics/ask` — Explain the supported question grammar near the input. Verify localized examples remain usable and show interpreted event, count definition and time scope clearly.
- [ ] `/graphs` — Show the saved question's own time and visualization settings alongside the global controls. Check cached graphs when tenant, chart type or time range changes.
- [ ] `/questions` — Clarify saved-question editing with searchable event selection and explicit match-mode descriptions. Replace the browser delete prompt with a named confirmation.

### Activity and intelligence

- [ ] `/events` — Keep common filters compact and disclose advanced payload search. Verify tenant/session filters, loading and pagination when filters change.
- [ ] `/events/[id]` — Verify missing-event and failed-load states separately. Keep ownership, copyable payload and related-session navigation accessible on narrow screens.
- [ ] `/stream` — Verify live/paused/reconnecting states, filters and pause/resume with populated streams and intermittent failures.
- [ ] `/sessions` — Reconcile help text describing the latest 100 sessions with server-side pagination. Verify sorting and filtering against the global time scope.
- [ ] `/sessions/[id]` — Separate the journey and event table clearly; verify checkpoint recovery, duplicate events and empty sessions without discarding useful history.
- [ ] `/users` — Verify searchable profile filtering and refresh with server-paginated profiles and recent events. Page-level charts and independent pagination are implemented.
- [ ] `/users/[id]` — Distinguish missing identity fields from failed data loads. Verify links between recent events and sessions and clearly label the time scope.
- [ ] `/intelligence` — Verify model download feedback, inference-log filtering and actionable overview links against populated tenant data.
- [ ] `/leaderboards` — Verify score-change feedback and preview accuracy with populated boards. Settings, standings, score analytics and player moderation now have separate tabs.

### Product

- [ ] `/cohorts` — Separate the basic editor, advanced preview and saved cohorts. Show snapshot freshness and materialization status; confirm deletion with the cohort name.
- [ ] `/feature-flags` — Confirm tenant-scoped enable/disable changes and show pending state per row. Separate creating a flag from browsing existing flags.
- [ ] `/experiments` — Replace the always-visible assignment form with an action on a selected experiment. Offer searchable experiment selection and confirm destructive lifecycle changes.
- [ ] `/schemas` — Separate registration from the version list. Provide schema validation and a readable compatibility comparison before registering a version.
- [ ] `/test-event` — Keep payload preview and send result together. Verify tenant and event selection, validation and the bounded recent-event sample.
- [ ] `/cdn-test` — Separate setup, test execution and results. Verify API-key masking, rotation confirmation and clear diagnostics for failed script or endpoint requests.

### Operations

- [ ] `/operations` — Replace generic JSON rows with concise resource summaries and links. Keep global and tenant-scoped panels distinct and handle partial failures.
- [ ] `/alerts` — Group metric, event, threshold and delivery settings in the editor. Verify test delivery feedback and confirmation for changes affecting active rules.
- [ ] `/anomalies` — Make severity and evidence easy to scan; verify time scope and link investigations to relevant events.
- [ ] `/dead-letters` — Show destination and payload details before replay. Replace browser confirmations and add copy success/failure feedback.
- [ ] `/replay` — Show tenant, exact range and duplicate-event consequences in a confirmation dialog. Verify uncertain-operation recovery and retry/discard guidance.
- [ ] `/slo` — Label process-start availability and budget units consistently. Make the historical reporting limitation visible alongside the metrics.
- [ ] `/compression` — Break the long inventory into assessment, storage and recommendations. Keep global diagnostics separate from tenant actions and verify owner-only prune confirmation.
- [ ] `/aggregations` — Validate interval and filter JSON inline. Replace browser confirmations with a backfill impact summary and show refresh status per operation.

### Administration

- [ ] `/tenants` — Separate tenant creation from the directory. Verify deletion and credential actions identify the target and provide clear recovery feedback.
- [ ] `/tenants/[id]` — Group identity, usage, quotas and destructive actions into distinct sections. Label the hourly chart as a sample and verify credential reveal/rotation and data deletion safeguards.
- [ ] `/admin-users` — Separate invitation from editing, show role implications and verify server pagination after changes or removal.
- [ ] `/admin-teams` — Separate team creation, membership and rename flows. Use named confirmation dialogs for team/member removal and searchable user selection for membership.
- [ ] `/audit-log` — Provide readable actor/action/target summaries with expandable evidence. Verify server sorting and pagination retain filters.

#