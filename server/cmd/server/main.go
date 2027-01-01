package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"strings"
	"time"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/metrics"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/rankings"
	"github.com/arashrasoulzadeh/eye/internal/observability"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))

func cors(origins string, next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, origin := range strings.Split(origins, ",") {
		if value := strings.TrimSpace(origin); value != "" {
			allowed[value] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowed["*"] || allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			if origin != "" {
				w.Header().Add("Access-Control-Expose-Headers", "Retry-After")
			}
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type,x-api-key,x-admin-key,Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	lifecycle := newServerLifecycle()
	defer lifecycle.stop()
	cfg, err := config.Load()
	if err != nil {
		logger.Error("config load failed", "err", err)
		os.Exit(1)
	}
	if err := cfg.ValidateForProduction(); cfg.DBMigrationMode != "only" && err != nil {
		logger.Error("invalid production configuration", "err", err)
		os.Exit(1)
	}
	shutdownTracing, err := observability.Setup(context.Background(), cfg.OTLPEndpoint)
	if err != nil {
		logger.Error("otlp tracing setup failed", "err", err)
		os.Exit(1)
	}
	defer func() {
		traceCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = shutdownTracing(traceCtx)
	}()
	db, err := storage.OpenDatabase(cfg)
	if err != nil {
		logger.Error("db open failed", "err", err)
		os.Exit(1)
	}
	pool, err := db.DB()
	if err != nil {
		logger.Error("database pool unavailable", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	repo := repository.New(db)
	if err := prepareDatabase(context.Background(), db, cfg); err != nil {
		logger.Error("database preparation failed", "err", err)
		os.Exit(1)
	}
	if cfg.DBMigrationMode == "only" {
		logger.Info("database migrations completed")
		return nil
	}
	ingestDB, closeIngestDB, err := openIngestDatabase(context.Background(), db, cfg)
	if err != nil {
		logger.Error("ingestion database preparation failed", "err", err)
		os.Exit(1)
	}
	defer closeIngestDB()
	if cfg.MaterializedQuotaUsage {
		if err:=storage.ValidateMaterializedQuotaUsage(ingestDB);err!=nil {
			logger.Error("materialized quota preparation failed","err",err)
			os.Exit(1)
		}
	}
	geoIPPath := cfg.GeoIPDatabasePath
	if cfg.SessionDisableIP { geoIPPath = "" }
	geoIP, err := service.OpenGeoIP(geoIPPath)
	if err != nil {
		logger.Error("geoip database open failed", "path", cfg.GeoIPDatabasePath, "err", err)
		os.Exit(1)
	}
	intelligenceSvc := &service.UserIntelligenceService{DB: db}
	modelRegistry := service.ModelRegistry{Root: cfg.ModelRegistryDir}
	intelligenceCtx, cancelIntelligence := context.WithCancel(context.Background())
	defer cancelIntelligence()
	modelUpdates := service.NewGlobalModelUpdates()
	go service.RunGlobalModelJob(intelligenceCtx, intelligenceSvc, modelUpdates, logger)
	go service.RunUserIntelligenceJob(intelligenceCtx, intelligenceSvc, &modelRegistry, time.Hour, logger)
	go service.RunIntelligenceEvaluationJob(intelligenceCtx, intelligenceSvc, time.Hour, logger)
	defer geoIP.Close()
	if updated, backfillErr := geoIP.Backfill(db); backfillErr != nil {
		logger.Error("geoip backfill failed", "err", backfillErr)
	} else if updated > 0 {
		logger.Info("geoip sessions backfilled", "updated", updated)
	}
	adminSvc := &service.AdminService{Repo: repo, Salt: cfg.APIKeySalt, APIKeyTTL: time.Duration(cfg.APIKeyTTLHours) * time.Hour}
	verifyTenantKey := adminSvc.VerifyAPIKey
	var bootstrap *service.IngestBootstrap
	if ingestDB != db {
		bootstrap = &service.IngestBootstrap{DB: ingestDB, Salt: cfg.APIKeySalt}
		verifyTenantKey = bootstrap.VerifyTenantKey
	}
	expSvc := &service.ExperimentService{DB: db}
	// Both ingestion pipelines share the per-tenant event admission budget.
	tenantLimiter := service.NewTenantRateLimiter()
	// Independent tenant-scoped request budgets for client endpoints. Event
	// admission keeps its existing separate per-event and durable quotas.
	allowLegacySessions := cfg.ClientSessionMode == "legacy" || cfg.ClientSessionMode == "dual"
	if allowLegacySessions {
		logger.Warn("temporary legacy client session authentication enabled", "mode", cfg.ClientSessionMode)
	}
	clientRequestBudget := func() func(string) (bool, error) {
		limiter := service.NewTenantRateLimiter()
		return func(id string) (bool, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var tenant model.Tenant
			if err := db.WithContext(ctx).Select("tier").First(&tenant, "id = ?", id).Error; err != nil {
				return false, err
			}
			return limiter.Allow(id, tenant.Tier), nil
		}
	}
	quotaLimiter := &service.TenantQuotaLimiter{DB: db}
	// Phase 14: real-time per-tenant event counters, streamed live over
	// gRPC (LiveCounters below). liveCounters is bumped synchronously by
	// IngestService on every accepted event.
	liveCounters := service.NewLiveCounterHub()
	// Phase 14: real-time per-session updates (EventCount, LastSeen),
	// streamed live via SSE. liveSessions is updated by both IngestService
	// (sync path) and StreamIngestPipeline (async path) on every accepted event.
	liveSessions := service.NewLiveSessionHub()
	piiFields := strings.Split(cfg.PIIFields, ",")
	svc := &service.IngestService{Repo: repo, ExpSvc: expSvc, TierLimiter: tenantLimiter, QuotaLimiter: quotaLimiter, Counters: liveCounters, Sessions: liveSessions, PIIFields: piiFields, DetectPII: cfg.PIIDetection, SchemaMode: cfg.SchemaMode}
	if cfg.DBDriver == "postgres" || cfg.DBDriver == "postgresql" || cfg.DBDriver == "timescale" {
		svc.SetTenantContext = storage.SetTenantContext
	}
	mux := http.NewServeMux()
	mux.Handle("/healthz", handler.HealthHandler{})
	// Phase 14: audit log for admin actions. Audit must sit INSIDE AdminAuth
	// so a request that fails authentication is never logged as an action —
	// only requests that actually passed admin auth reach it. See
	// handler.Audit's doc comment for the single-shared-admin-key caveat.
	adminAuth := func(h http.Handler) http.Handler {
		return handler.AdminWorkspaceAuth(db, cfg.AdminKey, handler.Audit(db, h))
	}
	adminUserAuth := func(h http.Handler) http.Handler {
		return handler.AdminWorkspaceRoleAuth(db, cfg.AdminKey, []string{"owner", "admin"}, handler.Audit(db, h))
	}
	mux.Handle("/admin-sessions", &handler.AdminSessionsHandler{DB: db, AdminKey: cfg.AdminKey})
	mux.Handle("/tenants", adminAuth(&handler.TenantsHandler{Svc: adminSvc}))
	mux.Handle("/tenants/", adminAuth(&handler.TenantsHandler{Svc: adminSvc}))
	mux.Handle("/tenants/data/", adminAuth(&handler.TenantDataHandler{DB: db, Sessions: liveSessions}))
	mux.Handle("/tenant-usage/", adminAuth(&handler.UsageHandler{DB: db, Svc: &service.UsageService{DB: db}}))
	mux.Handle("/schemas", adminAuth(&handler.SchemasHandler{Svc: adminSvc, PIIFields: piiFields, DetectPII: cfg.PIIDetection}))
	mux.Handle("/schemas/", adminAuth(&handler.SchemasHandler{Svc: adminSvc, PIIFields: piiFields, DetectPII: cfg.PIIDetection}))
	// /sessions accepts the admin key OR a tenant's own API key for POST
	// (session creation) — a public CDN SDK running in the browser must be
	// able to call this with only its tenant key, never the admin key.
	setTenantContext := storage.SetTenantContext
	if cfg.DBDriver != "postgres" && cfg.DBDriver != "postgresql" && cfg.DBDriver != "timescale" {
		setTenantContext = nil
	}
	sessionsHandler := &handler.SessionsHandler{DB: db, AllowClient: clientRequestBudget(), IssueLegacyClientID: cfg.ClientSessionMode == "legacy", SetTenantContext: setTenantContext, GeoIP: geoIP, Intelligence: intelligenceSvc, DisableIP: cfg.SessionDisableIP, DisableUserAgent: cfg.SessionDisableUserAgent, DisableDeviceInfo: cfg.SessionDisableDeviceInfo, PIIFields: piiFields, DetectPII: cfg.PIIDetection}
	adminSessions := adminAuth(sessionsHandler)
	createSession := handler.TenantOrAdminAuth(cfg.AdminKey, verifyTenantKey, handler.Audit(db, sessionsHandler))
	mux.HandleFunc("/sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.Header.Get("x-admin-session") == "" {
			createSession.ServeHTTP(w, r)
			return
		}
		adminSessions.ServeHTTP(w, r)
	})
	intelligenceHandler := &handler.IntelligenceHandler{Svc: intelligenceSvc, Registry: modelRegistry, Updates: modelUpdates}
	mux.Handle("/intelligence/users", adminAuth(intelligenceHandler))
	complianceSvc := &service.ComplianceService{DB: db, Sessions: liveSessions}
	mux.Handle("/compliance/erase", adminAuth(&handler.ComplianceHandler{Svc: complianceSvc}))
	eventsHandler := adminAuth(&handler.EventsHandler{DB: db, Intelligence: intelligenceSvc})
	mux.Handle("/events", eventsHandler)
	mux.Handle("/events/", eventsHandler)
	qs := &service.QueryService{DB: db, VerifyErasureRevision: true}
	if cfg.DBDriver == "postgres" || cfg.DBDriver == "postgresql" || cfg.DBDriver == "timescale" {
		qs.SetTenantContext = storage.SetTenantContext
	}
	mux.Handle("/query", adminAuth(&handler.QueryHandler{Svc: qs, Intelligence: intelligenceSvc}))
	mux.Handle("/query-explorer", adminUserAuth(&handler.QueryExplorerHandler{Svc: qs}))
	analyticsSvc := &service.AnalyticsService{DB: db, SetTenantContext: setTenantContext}
	bucketSvc := &service.BucketService{DB: db}
	if err := bucketSvc.Backfill(); err != nil {
		logger.Error("event bucket backfill failed", "err", err)
	}
	mux.Handle("/analytics/funnel", adminAuth(&handler.FunnelHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/journeys", adminAuth(&handler.JourneyHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/funnel/pinned", adminAuth(&handler.PinnedFunnelHandler{DB: db}))
	mux.Handle("/analytics/funnel/suggested", adminAuth(&handler.SuggestedFunnelHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/retention", adminAuth(&handler.RetentionHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/ask", adminAuth(&handler.NaturalAnalyticsHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/calculated-metric", adminAuth(&handler.CalculatedMetricHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/views", adminAuth(&handler.AnalyticsViewsHandler{DB: db}))
	mux.Handle("/analytics/views/", adminAuth(&handler.AnalyticsViewsHandler{DB: db}))
	mux.Handle("/analytics/session-events", adminAuth(&handler.SessionEventsHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/devices", adminAuth(&handler.DeviceBreakdownHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/top-n", adminAuth(&handler.TopNHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/sliding-window", adminAuth(&handler.SlidingWindowHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/distinct-sessions", adminAuth(&handler.DistinctSessionsHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/percentiles", adminAuth(&handler.PercentilesHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/geography", adminAuth(&handler.GeoBreakdownHandler{Svc: analyticsSvc}))
	mux.Handle("/analytics/buckets", adminAuth(&handler.BucketsHandler{Svc: bucketSvc}))
	mux.Handle("/export/events", adminAuth(&handler.ExportHandler{Svc: qs}))
	cohortSvc := &service.CohortService{DB: db, SetTenantContext: setTenantContext}
	mux.Handle("/cohorts", adminAuth(&handler.CohortsHandler{Svc: cohortSvc}))
	mux.Handle("/cohorts/preview", adminAuth(&handler.CohortPreviewHandler{Svc: qs}))
	mux.Handle("/cohorts/", adminAuth(&handler.CohortsHandler{Svc: cohortSvc}))
	aggSvc := &service.AggregatorService{DB: db}
	mux.Handle("/aggregations", adminAuth(&handler.AggregationsHandler{Svc: aggSvc}))
	mux.Handle("/aggregations/", adminAuth(&handler.AggregationsHandler{Svc: aggSvc}))
	mux.Handle("/aggregations/export", adminAuth(&handler.AggregationExportHandler{Svc: aggSvc, Client: &service.HTTPWebhookClient{Client: http.DefaultClient}}))
	mux.Handle("/experiments", adminAuth(&handler.ExperimentsHandler{Svc: expSvc}))
	mux.Handle("/experiments/", adminAuth(&handler.ExperimentsHandler{Svc: expSvc}))

	// Phase 14: per-tenant feature flags. Nothing in this codebase gates
	// behavior on one yet — the deliverable is the capability to define
	// and check flags per tenant.
	flagSvc := &service.FeatureFlagService{DB: db}
	mux.Handle("/feature-flags", adminAuth(&handler.FeatureFlagsHandler{Svc: flagSvc}))
	// Both ingest handlers use the durable queue depth for adaptive sampling.
	sampler := service.NewSamplingControllerWithThresholds(cfg.IngestSamplingLowDepth, cfg.IngestSamplingHighDepth)

	// Phase 12: retention + the ingest rate limit become genuinely
	// DB-backed and live-updatable via PUT /settings (see settings.go) —
	// not just env-file values read once at startup.
	settingsSvc := &service.SettingsService{Repo: repo, DefaultRetentionHours: cfg.RetentionHours, DefaultRateLimitPerSecond: 50}
	mux.Handle("/settings", adminAuth(&handler.SettingsHandler{Svc: settingsSvc}))
	liveLimiter := &service.LiveRateLimiter{Provider: settingsSvc}

	ingestQueue := &service.IngestQueue{DB: ingestDB, SetTenantContext: svc.SetTenantContext, Sessions: liveSessions, MinPerDrain: cfg.IngestDrainMinEvents, AdaptiveMaxPerDrain: cfg.IngestDrainAdaptiveMaxEvents, EnforceQuotas: true, MaterializedQuotaUsage: cfg.MaterializedQuotaUsage}
	queuedIngest := *svc
	queuedIngest.Queue = ingestQueue
	if ingestDB != db { queuedIngest.ScopedPreflight = ingestDB }
	ih := &handler.IngestHandler{Svc: &queuedIngest, Sampler: sampler, Limiter: liveLimiter}
	lookupSessionTenant := func(sessionID string) (string, bool) {
		var session model.Session
		if err := db.First(&session, "id = ?", sessionID).Error; err != nil {
			return "", false
		}
		return session.TenantID, true
	}
	ingestAuth := func(next http.Handler) http.Handler {
		if bootstrap != nil {
			return handler.ClientSessionIngestAuthWithLegacy(cfg.AdminKey, allowLegacySessions, handler.TenantIngestAuthWithBatch(cfg.AdminKey, bootstrap.Authenticate, next))
		}
		return handler.ClientSessionIngestAuthWithLegacy(cfg.AdminKey, allowLegacySessions, handler.TenantIngestAuth(cfg.AdminKey, verifyTenantKey, lookupSessionTenant, next))
	}
	mux.Handle("/ingest", ingestAuth(ih))
	// Receipts expose identity membership only. Use a separate bounded
	// limiter and the same credential/session bootstrap as ingestion, but
	// never allow the admin-key bypass to create an unscoped lookup.
	receiptLookup := &handler.IngestReceiptLookupHandler{DB: ingestDB, AllowClient: clientRequestBudget(), SetTenantContext: svc.SetTenantContext, Limiter: &service.LiveRateLimiter{Provider: settingsSvc}}
	var receiptAuth http.Handler
	if bootstrap != nil {
		receiptAuth = handler.TenantIngestAuthWithBatch("", bootstrap.Authenticate, receiptLookup)
	} else {
		receiptAuth = handler.TenantIngestAuth("", verifyTenantKey, lookupSessionTenant, receiptLookup)
	}
	mux.Handle("/ingest/receipts", http.MaxBytesHandler(handler.ClientSessionIngestAuthWithLegacy("", allowLegacySessions, receiptAuth), handler.MaxReceiptLookupBytes))

	streamPipeline := &service.StreamIngestPipeline{Repo: repo, Queue: ingestQueue, TierLimiter: tenantLimiter, QuotaLimiter: quotaLimiter, PIIFields: piiFields, DetectPII: cfg.PIIDetection, SchemaMode: cfg.SchemaMode}
	if ingestDB != db {
		streamPipeline.ScopedPreflight = ingestDB
		streamPipeline.SetTenantContext = storage.SetTenantContext
	}
	streamCtx, cancelStream := context.WithCancel(context.Background())
	defer cancelStream()
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		ingestQueue.Run(streamCtx, logger)
	}()
	go liveSessions.RunRevisionWatcher(streamCtx, db, logger)
	mux.Handle("/readyz", handler.ReadinessHandler{Ping: func(ctx context.Context) error {
		pool, err := db.DB()
		if err != nil {
			return err
		}
		if err := pool.PingContext(ctx); err != nil {
			return err
		}
		ingestPool, err := ingestDB.DB()
		if err != nil { return err }
		if err := ingestPool.PingContext(ctx); err != nil { return err }
		return ingestQueue.CheckReady(ctx)
	}})
	mux.Handle("/ingest/stream", ingestAuth(&handler.IngestHandler{Svc: streamPipeline, Sampler: sampler, Limiter: liveLimiter}))
	mux.Handle("/aggregate-counts", adminAuth(&handler.AggregateCountsHandler{DB: db}))

	mux.Handle("/compression/assessment", adminUserAuth(&handler.CompressionHandler{DB: db}))
	mux.Handle("/compression/prune", handler.AdminWorkspaceRoleAuth(db, cfg.AdminKey, []string{"owner"}, handler.Audit(db, &handler.CompressionExecuteHandler{DB: db})))
	mux.Handle("/metrics", adminAuth(&handler.MetricsHandler{DB: db}))
	mux.Handle("/slo", adminAuth(handler.SLOHandler{}))
	// Dashboard cache: serves pre-computed metrics updated by a background job.
	dashboardCacheSvc := &service.DashboardCacheService{DB: db}
	mux.Handle("/admin/dashboard-layouts", adminAuth(&handler.DashboardLayoutsHandler{DB: db}))
	mux.Handle("/dashboard-cache", adminAuth(&handler.DashboardCacheHandler{Svc: dashboardCacheSvc}))
	questionSvc := &service.QuestionService{DB: db}
	questionsHandler := adminAuth(&handler.QuestionsHandler{Svc: questionSvc})
	mux.Handle("/questions", questionsHandler)
	mux.Handle("/questions/", questionsHandler)
	boards := rankings.Service{DB: db, Verify: verifyTenantKey, Scope: setTenantContext, AllowClient: clientRequestBudget(), AllowLegacySessionID: allowLegacySessions}
	boardsReady := cfg.DBMigrationMode != "external" || db.Migrator().HasTable(&rankings.Board{})
	var publicBoards, manageBoards http.Handler
	if boardsReady {
		publicBoards = boards.Handler(false)
		manageBoards = adminUserAuth(boards.Handler(true))
	} else {
		logger.Warn("leaderboards unavailable until external database migration and restart")
		publicBoards = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "leaderboards unavailable", http.StatusServiceUnavailable)
		})
		manageBoards = adminUserAuth(publicBoards)
	}
	mux.Handle("/leaderboards", publicBoards)
	mux.Handle("/leaderboards/", publicBoards)
	mux.Handle("/players/", publicBoards)
	mux.Handle("/admin/leaderboards", manageBoards)
	mux.Handle("/admin/leaderboards/", manageBoards)
	mux.Handle("/event-options", adminAuth(&handler.EventOptionsHandler{DB: db}))
	// Phase 14: SSE bridge for the admin panel, since a browser can't speak
	// gRPC directly — wraps the same liveCounters hub the LiveCounters gRPC
	// stream above serves.
	mux.Handle("/live-counters", adminAuth(&handler.LiveCountersHandler{Hub: liveCounters, Query: qs}))
	// Phase 14: SSE bridge for live per-session updates (EventCount, LastSeen).
	mux.Handle("/live-session", adminAuth(&handler.LiveSessionHandler{DB: db}))
	// Phase 14: SSE bridge for live per-session events.
	mux.Handle("/live-events", adminAuth(&handler.LiveEventsHandler{Hub: liveSessions, DB: db, Intelligence: intelligenceSvc}))

	// Phase 9: real Prometheus exposition, separate from the JSON dashboard
	// stats already served at /metrics above (that path predates this work
	// and the admin UI depends on its JSON shape, so it's left alone rather
	// than overloading one path with two incompatible response formats).
	metrics.Init()
	mux.Handle("/metrics/prometheus", promhttp.Handler())
	metrics.RefreshDatabaseStats(db)
	queueCtx, cancelQueue := context.WithCancel(context.Background())
	defer cancelQueue()
	go func() {
		ticker := time.NewTicker(time.Second)
		statsTicker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		defer statsTicker.Stop()
		for {
			select {
			case <-queueCtx.Done():
				return
			case <-ticker.C:
				depth := ingestQueue.Depth()
				metrics.StreamQueueDepth.Set(float64(depth))
				metrics.IngestOldestPending.Set(ingestQueue.OldestPendingUnix())
				metrics.IngestLastDrain.Set(ingestQueue.LastSuccessfulDrainUnix())
				ready := 0.0
				if ingestQueue.CheckReady(queueCtx) == nil {
					ready = 1
				}
				metrics.IngestWorkerReady.Set(ready)
				metrics.IngestSampleRate.Set(sampler.UpdateRate(depth))
			case <-statsTicker.C:
				metrics.RefreshDatabaseStats(db)
			}
		}
	}()

	retentionCtx, cancelRetention := context.WithCancel(context.Background())
	defer cancelRetention()
	if boardsReady { go boards.Run(retentionCtx) }
	go storage.RunRetentionJob(retentionCtx, storage.NewTimescaleRepo(db), settingsSvc.CurrentRetention, time.Hour, logger)
	go storage.RunIngestReceiptRetentionJob(retentionCtx, db, time.Duration(cfg.IngestReceiptRetentionHours)*time.Hour, logger)

	cohortCtx, cancelCohort := context.WithCancel(context.Background())
	defer cancelCohort()
	go service.RunCohortMaterializationJob(cohortCtx, cohortSvc, 5*time.Minute, logger)

	aggCtx, cancelAgg := context.WithCancel(context.Background())
	defer cancelAgg()
	go service.RunAggregationJob(aggCtx, aggSvc, 5*time.Minute, logger)

	alertSvc := &service.AlertService{DB: db, DeadLetterNotifyURL: cfg.DeadLetterNotifyURL}
	if cfg.SMTPHost != "" {
		alertSvc.EmailClient = &service.SMTPWebhookClient{Host: cfg.SMTPHost, Port: cfg.SMTPPort, From: cfg.SMTPFrom, User: cfg.SMTPUser, Password: cfg.SMTPPassword}
	}
	mux.Handle("/alerts", adminAuth(&handler.AlertsHandler{Svc: alertSvc}))
	mux.Handle("/alerts/", adminAuth(&handler.AlertsHandler{Svc: alertSvc}))
	alertCtx, cancelAlert := context.WithCancel(context.Background())
	defer cancelAlert()
	go service.RunAlertJob(alertCtx, alertSvc, &service.HTTPWebhookClient{}, time.Minute, logger)

	// Phase 14: webhook delivery retries + dead-letter queue (see
	// DispatchWithRetry, now used by RunAlertJob above) and a listing
	// endpoint for deliveries that exhausted every retry.
	deadLetters := adminAuth(&handler.WebhookDeadLetterHandler{Svc: &service.WebhookDeadLetterService{DB: db, EmailClient: alertSvc.EmailClient}})
	mux.Handle("/webhooks/dead-letter", deadLetters)
	mux.Handle("/webhooks/dead-letter/", deadLetters)

	// Phase 14: event replay — re-ingests a tenant's historical events for a
	// time range through the real ingest path (see service.ReplayService's
	// doc comment for the additive, non-duplicating design).
	mux.Handle("/replay", adminAuth(&handler.ReplayHandler{Svc: &service.ReplayService{DB: db, Ingest: &queuedIngest}}))

	// Phase 14: audit log listing (writes happen via the Audit middleware
	// wrapping adminAuth above).
	mux.Handle("/audit-log", adminAuth(&handler.AuditLogHandler{DB: db}))
	mux.Handle("/admin-users", adminUserAuth(&handler.AdminUsersHandler{DB: db}))
	mux.Handle("/admin-users/", adminUserAuth(&handler.AdminUsersHandler{DB: db}))
	mux.Handle("/admin-users/accept", &handler.AdminInvitationHandler{DB: db})
	mux.Handle("/admin-teams", adminUserAuth(&handler.AdminTeamsHandler{DB: db}))
	mux.Handle("/admin-teams/", adminUserAuth(&handler.AdminTeamsHandler{DB: db}))

	// Phase 8: basic statistical (z-score over a rolling window) anomaly
	// detection, sampled from the same materialized AggregateCount read
	// model as the alert job — see anomaly.go's doc comments for why this is
	// a named simple method, not "ML".
	anomalySvc := service.NewAnomalyService(db)
	mux.Handle("/anomalies", adminAuth(&handler.AnomaliesHandler{Svc: anomalySvc}))
	anomalyCtx, cancelAnomaly := context.WithCancel(context.Background())
	defer cancelAnomaly()
	go service.RunAnomalySamplingJob(anomalyCtx, anomalySvc, 5*time.Minute, logger)

	// Phase 11: periodic local-filesystem snapshots (see snapshot.go for why
	// this is a local substitute, not real S3).
	snapshotSvc := &service.SnapshotService{DB: db, DBPath: cfg.DBPath, Store: &service.LocalFSSnapshotStore{Dir: cfg.SnapshotDir}}
	snapshotCtx, cancelSnapshot := context.WithCancel(context.Background())
	defer cancelSnapshot()
	go service.RunSnapshotJob(snapshotCtx, snapshotSvc, time.Hour, func(err error) {
		logger.Error("snapshot job failed", "err", err)
	})

	// Dashboard cache: periodic refresh of pre-computed dashboard metrics.
	// Default 1 minute, configurable via settings.
	dashboardCacheCtx, cancelDashboardCache := context.WithCancel(context.Background())
	defer cancelDashboardCache()
	go service.RunDashboardCacheJob(dashboardCacheCtx, dashboardCacheSvc, time.Minute, logger)

	// Phase 6: gRPC server-streaming QueryStream, backed by the same
	// DB-connected QueryService as the REST /query endpoint. This process
	// (not the separate in-memory server/cmd/collector) owns the DB, so
	// QueryStream is served here; CreateSession/Ingest/IngestStream remain
	// the collector binary's responsibility.
	grpcLis, err := net.Listen("tcp", ":50052")
	if err != nil {
		logger.Error("grpc listen failed", "err", err)
		os.Exit(1)
	}
	gs := grpc.NewServer(grpc.ChainStreamInterceptor(lifecycle.streamInterceptor, handler.AdminGRPCStreamAuth(db, cfg.AdminKey)))
	eyev1.RegisterCollectorServer(gs, &service.QueryStreamServer{Svc: qs, PageSize: 100, Hub: liveCounters})
	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("eye.v1.Collector", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(gs, healthSrv)
	reflection.Register(gs)
	defer grpcLis.Close()
	logger.Info("grpc query server listening", "addr", ":50052")

	logger.Info("server starting", "addr", cfg.Addr())
	origins := cfg.CORSOrigins
	if origins == "" && !strings.EqualFold(os.Getenv("EYE_ENV"), "production") {
		origins = "*"
	}
	// Bound header reads while preserving long-lived SSE responses.
	httpServer := &http.Server{
		Addr: cfg.Addr(),
		Handler: handler.Observability(cors(origins, lifecycle.httpHandler(mux))),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second,
	}
	httpLis, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return err
	}
	defer httpLis.Close()
	serveErr := serveUntilShutdown(ctx, lifecycle, httpServer, httpLis, gs, grpcLis, healthSrv, 20*time.Second)
	// The durable queue remains available to other replicas. Finish or roll
	// back the current drain transaction before closing database pools.
	cancelStream()
	cancelQueue()
	cancelIntelligence()
	cancelRetention()
	cancelCohort()
	cancelAgg()
	cancelAlert()
	cancelAnomaly()
	cancelSnapshot()
	cancelDashboardCache()
	select {
	case <-drainDone:
	case <-time.After(3*time.Second):
		logger.Warn("ingestion drain worker did not exit within shutdown budget")
	}
	if serveErr == nil {
		logger.Info("server shutdown complete")
	}
	return serveErr
}
