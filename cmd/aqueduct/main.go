package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/riverqueue/river"
	"go.opentelemetry.io/otel/metric"

	"github.com/vishalpatil20/aqueduct/internal/api"
	"github.com/vishalpatil20/aqueduct/internal/config"
	_ "github.com/vishalpatil20/aqueduct/internal/connector/github"
	_ "github.com/vishalpatil20/aqueduct/internal/connector/jira"
	_ "github.com/vishalpatil20/aqueduct/internal/connector/slack"
	"github.com/vishalpatil20/aqueduct/internal/store"
	"github.com/vishalpatil20/aqueduct/internal/sync"
	"github.com/vishalpatil20/aqueduct/internal/telemetry"
	"github.com/vishalpatil20/aqueduct/internal/version"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /healthz and exit 0 if healthy")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	cfg, err := config.Load()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, "aqueduct", cfg.LogLevel, cfg.LogFormat)
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("initialize telemetry", "error", err)
		os.Exit(1)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(shCtx)
	}()

	logger := tel.Logger
	logger.Info("starting aqueduct",
		"version", version.Version,
		"commit", version.Commit,
		"http_addr", cfg.HTTPAddr,
		"metrics_addr", cfg.MetricsAddr,
	)

	st, err := store.New(ctx, cfg.DatabaseURL, cfg.DatabaseMinConns, cfg.DatabaseMaxConns)
	if err != nil {
		logger.Error("connect to postgres", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	// Register queue depth observable gauge callback.
	_, err = tel.MeterProvider.Meter("aqueduct").RegisterCallback(func(cbCtx context.Context, o metric.Observer) error {
		depth, qErr := st.QueueDepth(cbCtx)
		if qErr != nil {
			return qErr
		}
		o.ObserveInt64(tel.Instruments.QueueDepth, depth)
		return nil
	}, tel.Instruments.QueueDepth)
	if err != nil {
		logger.Error("register queue depth callback", "error", err)
		os.Exit(1)
	}

	syncSvc := sync.NewService(st, tel.Instruments, logger, sync.Config{
		MaxConcurrent:  cfg.SyncMaxConcurrent,
		PageSize:       cfg.SyncPageSize,
		RequestTimeout: cfg.SyncRequestTimeout,
	})

	schedWorker := &sync.SchedulerWorker{
		Store:  st,
		Logger: logger,
	}

	workers := river.NewWorkers()
	river.AddWorker(workers, &sync.RunWorker{Service: syncSvc})
	river.AddWorker(workers, schedWorker)

	riverClient, err := store.NewRiverClient(
		st.Pool(),
		workers,
		cfg.QueueWorkers,
		[]*river.PeriodicJob{sync.NewPeriodicSchedule()},
		logger,
	)
	if err != nil {
		logger.Error("create river client", "error", err)
		os.Exit(1)
	}
	syncSvc.SetRiverClient(riverClient)
	schedWorker.RiverClient = riverClient

	if err := riverClient.Start(ctx); err != nil {
		logger.Error("start river client", "error", err)
		os.Exit(1)
	}

	router := api.NewRouter(api.ServerOptions{
		Store:            st,
		Sync:             syncSvc,
		Instruments:      tel.Instruments,
		Logger:           logger,
		BootstrapEnabled: cfg.BootstrapEnabled,
		BootstrapToken:   cfg.BootstrapToken,
	})

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", tel.Handler)
	metricsSrv := &http.Server{
		Addr:              cfg.MetricsAddr,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()
	go func() {
		if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("metrics server: %w", err)
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-errCh:
		logger.Error("server exited unexpectedly", "error", err)
	}

	shCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shCtx)
	_ = metricsSrv.Shutdown(shCtx)
	_ = riverClient.Stop(shCtx)
	logger.Info("aqueduct stopped cleanly")
}

func runHealthcheck() int {
	addr := os.Getenv("AQUEDUCT_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return 0
	}
	return 1
}
