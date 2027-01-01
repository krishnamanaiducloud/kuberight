package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kuberight/kuberight/internal/benchmark"
	"github.com/kuberight/kuberight/internal/config"
	"github.com/kuberight/kuberight/internal/fleet"
	"github.com/kuberight/kuberight/internal/forecast"
	"github.com/kuberight/kuberight/internal/httpapi"
	"github.com/kuberight/kuberight/internal/metrics"
	"github.com/kuberight/kuberight/internal/notify"
	"github.com/kuberight/kuberight/internal/pricing"
	"github.com/kuberight/kuberight/internal/provider"
	"github.com/kuberight/kuberight/internal/repository"
	"github.com/kuberight/kuberight/internal/repository/postgres"
	"github.com/kuberight/kuberight/internal/usage"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		if err := healthcheck(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "benchmark" {
		// The accuracy benchmark is offline and reproducible; it needs no
		// cluster, Prometheus, or configuration.
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(benchmark.Run(benchmark.DefaultConfig())); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "benchmark" && os.Args[2] == "--forecast-traces" {
		// Backtests the built-in forecasting engine on a measured trace.
		if err := benchmarkForecastTraces(os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "benchmark" && os.Args[2] == "--traces" {
		// Real-trace evaluation: rolling-origin folds with bootstrap
		// confidence intervals. The trace format is documented in
		// scripts/convert-bitbrains-trace.py.
		if err := benchmarkTraces(os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "prometheus-check" {
		// Run inside the pod (kubectl exec deploy/kuberight -- /app/kuberight
		// prometheus-check) to test Prometheus with the pod's own identity,
		// network path, and settings.
		os.Exit(prometheusCheck(os.Stdout))
	}
	if len(os.Args) > 1 && (len(os.Args) != 2 || os.Args[1] != "migrate") {
		fmt.Fprintln(os.Stderr, "usage: kuberight [healthcheck|migrate|prometheus-check|benchmark [--traces FILE | --forecast-traces FILE]]")
		os.Exit(2)
	}

	logger := httpapi.JSONLogger(slog.LevelInfo)
	slog.SetDefault(logger)
	applyMemoryLimit(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration is invalid", "error", err)
		os.Exit(1)
	}
	if len(os.Args) == 2 && os.Args[1] == "migrate" {
		if err := migrateDatabase(cfg, logger); err != nil {
			logger.Error("database migration failed", "error", err)
			os.Exit(1)
		}
		return
	}
	dependencies := httpapi.Dependencies{Logger: logger}
	store, err := openStore(cfg, logger)
	if err != nil {
		logger.Error("recommendation store initialization failed", "error", err)
		os.Exit(1)
	}
	if store != nil {
		defer store.Close()
		dependencies.Repository = store
	} else {
		// The handler and background fleet workers must share the same fallback
		// store. Production still warns because this state is process-local.
		dependencies.Repository = repository.NewMemory(10_000)
	}
	cfg = resolvePrometheus(cfg, logger)
	if cfg.PrometheusURL != "" {
		client, clientErr := metrics.NewPrometheusClient(metrics.PrometheusOptions{
			Endpoint: cfg.PrometheusURL, AllowHTTP: cfg.AllowInsecureUpstreams, Timeout: cfg.PrometheusTimeout, MaxInFlight: cfg.PrometheusMaxInFlight,
			BearerTokenFile: cfg.PrometheusBearerTokenFile, CAFile: cfg.PrometheusCAFile, TenantNamespace: cfg.PrometheusTenantNamespace,
			// Daily-step forecasts look back up to 180 days; the point bound
			// still stops a long range at a fine step.
			MaxRange:  180 * 24 * time.Hour,
			Logger:    logger,
			RequestID: httpapi.RequestIDFromContext,
		})
		if clientErr != nil {
			logger.Error("Prometheus client initialization failed", "error", clientErr)
			os.Exit(1)
		}
		host, viaProxy := client.Endpoint()
		// The token itself is never logged: only whether one is sent.
		logger.Info("Prometheus client ready", "source", cfg.PrometheusSource, "endpoint_host", host,
			"bearer_token", cfg.PrometheusBearerTokenFile != "", "ca_bundle", cfg.PrometheusCAFile != "",
			"tenant_namespace", cfg.PrometheusTenantNamespace, "via_proxy", viaProxy, "timeout", cfg.PrometheusTimeout.String())
		dependencies.Usage = usage.NewSource(client)
	}
	// Forecasting runs inside this process, bounded so it cannot take every
	// CPU the API has.
	dependencies.Forecaster = forecast.NewEngine(max(2, runtime.GOMAXPROCS(0)))
	if len(cfg.RemovedSettings) > 0 {
		logger.Warn("ignoring settings that no longer have any effect: forecasting is built in and KubeRight never changes workloads", "settings", cfg.RemovedSettings)
	}
	// webhook is the notifier to close at shutdown: the in-memory queue, or
	// the durable outbox dispatcher with the PostgreSQL store.
	var webhook interface {
		Close(context.Context) error
	}
	if cfg.WebhookURL != "" {
		queue, webhookErr := notify.NewWebhook(notify.Options{
			URL: cfg.WebhookURL, Secret: cfg.WebhookSecret, Format: cfg.WebhookFormat, AllowHTTP: cfg.AllowInsecureUpstreams, Logger: logger,
		})
		if webhookErr != nil {
			logger.Error("webhook initialization failed", "error", webhookErr)
			os.Exit(1)
		}
		webhook, dependencies.Notifier = queue, queue
		// A shared database makes delivery durable: events survive restarts,
		// are retried with backoff, and are dead-lettered for replay.
		if outbox, durable := dependencies.Repository.(repository.NotificationOutbox); durable && dependencies.Repository.Kind() == "postgres" {
			dispatcher := notify.NewDurable(queue, outbox, nil)
			webhook, dependencies.Notifier, dependencies.Outbox = dispatcher, dispatcher, outbox
			logger.Info("webhook delivery is durable through the PostgreSQL outbox")
		}
	}
	if cfg.OpenCostURL != "" {
		pricer, pricerErr := pricing.NewOpenCost(pricing.OpenCostOptions{
			Endpoint: cfg.OpenCostURL, AllowHTTP: cfg.AllowInsecureUpstreams,
			Fallback: pricing.Static{CPUCoreHour: cfg.CostCPUCoreHour, MemoryGiBHour: cfg.CostMemoryGiBHour},
			Logger:   logger,
		})
		if pricerErr != nil {
			logger.Error("OpenCost pricing initialization failed", "error", pricerErr)
			os.Exit(1)
		}
		dependencies.Pricer = pricer
	}
	if cfg.InventoryEnabled {
		inventory, inventoryErr := provider.NewKubernetesProvider(cfg)
		if inventoryErr != nil {
			logger.Error("Kubernetes inventory initialization failed", "error", inventoryErr)
			os.Exit(1)
		}
		dependencies.Provider = inventory
	}
	dependencies.ProtectAPI = true
	dependencies.Demo = os.Getenv("KUBERIGHT_DEMO") == "true"
	if file := os.Getenv("KUBERIGHT_IDENTITY_FILE"); file != "" {
		if store == nil || dependencies.Demo || os.Getenv("KUBERIGHT_TLS_DIR") == "" {
			logger.Error("sign-in requires TLS and PostgreSQL with demo disabled")
			os.Exit(1)
		}
		dependencies.Identity, err = httpapi.NewIdentity(file, cfg.BasePath, store.Pool())
		if err != nil {
			logger.Error("identity settings or migration invalid")
			os.Exit(1)
		}
	}
	handler, err := httpapi.NewHandler(cfg, dependencies)
	if err != nil {
		logger.Error("API initialization failed", "error", err)
		os.Exit(1)
	}
	server := httpapi.NewHTTPServer(cfg, handler)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if cfg.OperationMode != config.ModeObserve && dependencies.Usage != nil && dependencies.Provider != nil {
		fleetExecutor, fleetErr := httpapi.NewFleetScanExecutor(cfg, dependencies)
		if fleetErr != nil {
			logger.Error("fleet scan worker initialization failed", "error", fleetErr)
			os.Exit(1)
		}
		owner, hostnameErr := os.Hostname()
		if hostnameErr != nil || owner == "" {
			owner = "kuberight"
		}
		owner = fmt.Sprintf("%.96s-%d", owner, os.Getpid())
		if err := httpapi.EnsureDefaultScanSchedule(ctx, cfg, dependencies.Repository, logger, time.Now()); err != nil {
			// Not fatal: schedules can still be created from the dashboard.
			logger.Warn("the default scan schedule could not be created", "error", err)
		}
		go fleet.NewScheduler(dependencies.Repository, logger).Run(ctx)
		go fleet.NewWorker(dependencies.Repository, fleetExecutor, owner, logger).Run(ctx)
	}
	// Post-change verification needs live usage and the live workload spec.
	if cfg.VerificationInterval > 0 && dependencies.Usage != nil && dependencies.Provider != nil {
		verifier, verifierErr := httpapi.NewVerifier(cfg, dependencies)
		if verifierErr != nil {
			logger.Error("verifier initialization failed", "error", verifierErr)
			os.Exit(1)
		}
		go verifier.Run(ctx)
	}
	shutdownComplete := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
		if webhook != nil {
			if err := webhook.Close(shutdownContext); err != nil {
				logger.Warn("pending webhook events were not delivered before shutdown", "error", err)
			}
		}
		close(shutdownComplete)
	}()

	logger.Info("starting KubeRight API", "address", cfg.ListenAddress, "version", httpapi.Version, "commit", httpapi.Commit, "mode", cfg.OperationMode,
		"store", storeKind(store), "prometheus", cfg.PrometheusURL != "", "forecasting", forecast.EngineVersion, "costModel", cfg.CostConfigured())
	serve := server.ListenAndServe
	if dir := os.Getenv("KUBERIGHT_TLS_DIR"); dir != "" {
		serve = func() error { return server.ListenAndServeTLS(dir+"/tls.crt", dir+"/tls.key") }
	}
	if err := serve(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("API server failed", "error", err)
		os.Exit(1)
	}
	if ctx.Err() != nil {
		<-shutdownComplete
	}
	logger.Info("KubeRight API stopped")
}

// applyMemoryLimit sets the Go runtime's soft memory limit to 85% of the
// container limit (KUBERIGHT_MEMORY_LIMIT, in bytes, from the Downward API),
// so garbage collection works harder before the kernel OOM-kills the pod.
// An explicit GOMEMLIMIT wins.
func applyMemoryLimit(logger *slog.Logger) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	limit, ok := memoryTarget(os.Getenv("KUBERIGHT_MEMORY_LIMIT"))
	if !ok {
		return
	}
	debug.SetMemoryLimit(limit)
	logger.Info("Go memory limit set from the container limit", "bytes", limit)
}

func memoryTarget(raw string) (int64, bool) {
	limit, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || limit < 64<<20 {
		return 0, false
	}
	return limit / 100 * 85, true
}

// migrateDatabase is the bounded, one-shot entry point used by deployment
// orchestrators. Keeping DDL out of the serving process lets the runtime use
// a database role that cannot alter the schema.
func migrateDatabase(cfg config.Config, logger *slog.Logger) error {
	if cfg.DatabaseURL == "" {
		return errors.New("KUBERIGHT_DATABASE_URL is required for the migrate command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: 1})
	if err != nil {
		return err
	}
	defer store.Close()
	if err := postgres.MigratePortal(ctx, store.Pool()); err != nil {
		return fmt.Errorf("apply database migrations: %w", err)
	}
	logger.Info("database schema is current", "version", postgres.LatestSchemaVersion)
	return nil
}

func healthcheck() error {
	endpoint := os.Getenv("KUBERIGHT_HEALTHCHECK_URL")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080/healthz"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(endpoint) // #nosec G107 -- endpoint is an operator-owned container setting.
	if err != nil {
		return fmt.Errorf("health request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned %s", response.Status)
	}
	return nil
}

// openStore connects to PostgreSQL when configured. It returns nil, nil to
// select the in-process store. Migrations run only when explicitly enabled;
// otherwise the schema must already match this binary.
func openStore(cfg config.Config, logger *slog.Logger) (*postgres.Store, error) {
	if cfg.DatabaseURL == "" {
		logger.Warn("KUBERIGHT_DATABASE_URL is not set; recommendations and audit events are kept in memory and lost on restart")
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: int32(cfg.DatabaseMaxConns)})
	if err != nil {
		return nil, err
	}
	if cfg.DatabaseMigrate {
		if err := postgres.MigratePortal(ctx, store.Pool()); err != nil {
			store.Close()
			return nil, fmt.Errorf("apply database migrations: %w", err)
		}
		logger.Info("database schema is current", "version", postgres.LatestSchemaVersion)
	} else if err := postgres.VerifySchema(ctx, store.Pool()); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

func storeKind(store *postgres.Store) string {
	if store == nil {
		return "memory"
	}
	return store.Kind()
}

func benchmarkTraces(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	series, err := benchmark.ReadTraces(file)
	if err != nil {
		return err
	}
	config := benchmark.DefaultTraceConfig()
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(benchmark.RunTraces(benchmark.TraceDatasets(series, config), config))
}

func benchmarkForecastTraces(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	series, err := benchmark.ReadTraces(file)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(benchmark.RunForecastTraces(series, benchmark.DefaultForecastTraceConfig()))
}

// resolvePrometheus picks the Prometheus endpoint: the configured URL, or
// the cluster's monitoring stack when KubeRight can find it on its own.
func resolvePrometheus(cfg config.Config, logger *slog.Logger) config.Config {
	switch {
	case cfg.PrometheusURL != "":
		cfg.PrometheusSource = "configured"
		// A URL set by hand to OpenShift's in-cluster monitoring needs the
		// same ServiceAccount token and service CA that discovery uses;
		// without them the request fails TLS verification or gets 401.
		if tokenFile, caFile, ok := metrics.OpenShiftMonitoringCredentials(cfg.PrometheusURL, metrics.ServiceAccountDir); ok {
			if cfg.PrometheusBearerTokenFile == "" {
				cfg.PrometheusBearerTokenFile = tokenFile
			}
			if cfg.PrometheusCAFile == "" {
				cfg.PrometheusCAFile = caFile
			}
			cfg.PrometheusSource = "configured OpenShift monitoring URL with the ServiceAccount token and service CA"
		}
	case !cfg.PrometheusDiscovery:
		logger.Warn("Prometheus is not configured and discovery is disabled; recommendations and forecasts are unavailable")
	default:
		found, ok := metrics.DiscoverPrometheus(metrics.ServiceAccountDir, cfg.InventoryNamespace)
		if !ok {
			logger.Warn("Prometheus is not configured and no cluster monitoring stack was found; set KUBERIGHT_PROMETHEUS_URL")
			return cfg
		}
		cfg.PrometheusURL, cfg.PrometheusBearerTokenFile, cfg.PrometheusCAFile, cfg.PrometheusTenantNamespace = found.Endpoint, found.BearerTokenFile, found.CAFile, found.TenantNamespace
		cfg.PrometheusSource = found.Source
		logger.Info("Prometheus discovered", "source", found.Source, "endpoint", found.Endpoint)
	}
	return cfg
}
