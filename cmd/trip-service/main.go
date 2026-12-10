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
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/Hil-sys/TripGo-autumn/internal/config"
	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	pushgateway "github.com/Hil-sys/TripGo-autumn/internal/gateway/push"
	"github.com/Hil-sys/TripGo-autumn/internal/generated"
	httpserver "github.com/Hil-sys/TripGo-autumn/internal/http"
	"github.com/Hil-sys/TripGo-autumn/internal/http/domainerror"
	"github.com/Hil-sys/TripGo-autumn/internal/http/middleware"
	systemhandler "github.com/Hil-sys/TripGo-autumn/internal/http/system"
	addposhandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/addposition"
	createhandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/create"
	finishhandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/finish"
	gethandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/get"
	listposhandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/listpositions"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/postgres"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/postgres/transaction"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/telemetry"
	triprepo "github.com/Hil-sys/TripGo-autumn/internal/repository/trip"
	addposuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/addposition"
	createuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/create"
	finishuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/finish"
	getuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/get"
	listposuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/listpositions"
	posworker "github.com/Hil-sys/TripGo-autumn/internal/worker/positions"
)

const serviceName = "trip-service"

var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("application exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	logger := telemetry.NewLogger(cfg.LogLevel, serviceName)
	slog.SetDefault(logger)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	traceShutdown, err := telemetry.InitTracer(ctx, cfg.OtelEndpoint, serviceName, version, cfg.DeploymentEnvironment)
	if err != nil {
		logger.WarnContext(ctx, "failed to initialize tracer", slog.Any("error", err))
	}
	defer func() {
		shutdownCtx, sCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer sCancel()
		if traceShutdown != nil {
			_ = traceShutdown(shutdownCtx)
		}
	}()

	metrics, meterShutdown, err := telemetry.InitMeter(ctx, cfg.OtelEndpoint, serviceName, version, cfg.DeploymentEnvironment)
	if err != nil {
		logger.WarnContext(ctx, "failed to initialize meter", slog.Any("error", err))
	}
	defer func() {
		shutdownCtx, sCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer sCancel()
		if meterShutdown != nil {
			_ = meterShutdown(shutdownCtx)
		}
	}()

	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	txManager := transaction.NewTxManager(pool)
	repo := triprepo.NewRepository(txManager, cfg.Database.QueryTimeout)

	if err := metrics.RegisterActiveTrips(repo.CountActiveTrips); err != nil {
		logger.WarnContext(ctx, "failed to register active trips metric", slog.Any("error", err))
	}

	pushClient := pushgateway.NewClient(cfg.Push.HTTPURL, cfg.Push.RequestTimeout)

	posWorker := posworker.New(
		posworker.Config{
			CheckInterval: cfg.Positions.CheckInterval,
			StaleAfter:    cfg.Positions.StaleAfter,
			Workers:       cfg.Positions.Workers,
			QueueSize:     cfg.Positions.QueueSize,
			PushTimeout:   cfg.Push.RequestTimeout,
		},
		repo,
		pushClient,
		metrics,
		logger,
	)

	if err := metrics.RegisterPositionGauges(posWorker.QueueSize, posWorker.ActiveWorkers); err != nil {
		logger.WarnContext(ctx, "failed to register position worker metrics", slog.Any("error", err))
	}

	posWorker.Start()

	createUseCase := createuc.New(repo, txManager, logger)
	getUseCase := getuc.New(repo)
	finishUseCase := finishuc.New(repo, txManager, logger)
	addPosUseCase := addposuc.New(repo, txManager, posWorker)
	listPosUseCase := listposuc.New(repo)

	serverAdapter := httpserver.NewServer(
		createhandler.NewHandler(createUseCase, metrics, logger),
		gethandler.NewHandler(getUseCase, logger),
		finishhandler.NewHandler(finishUseCase, metrics, logger),
		addposhandler.NewHandler(addPosUseCase, metrics, logger),
		listposhandler.NewHandler(listPosUseCase, logger),
		systemhandler.NewHandler(repo),
	)

	r := chi.NewRouter()
	r.Use(middleware.Recovery(logger))
	r.Use(otelhttp.NewMiddleware(serviceName))
	r.Use(middleware.Logger(logger))
	r.Use(middleware.Metrics(metrics))

	api.HandlerWithOptions(serverAdapter, api.ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			field := "tripId"
			var invalidParamErr *api.InvalidParamFormatError
			if errors.As(err, &invalidParamErr) {
				field = invalidParamErr.ParamName
			}
			status, prob := domainerror.Problem(
				domain.ValidationError{Field: field, Reason: "must be a valid UUID"},
				r.URL.Path,
			)
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(prob)
		},
	})

	httpServer := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           r,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.InfoContext(ctx, "starting http server", slog.String("addr", cfg.HTTP.Addr))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		logger.Error("http server crashed", slog.Any("error", err))
		posWorker.Stop(context.Background())
		pushClient.Close()
		return fmt.Errorf("http server crashed: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down service gracefully")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer shutdownCancel()

	// Порядок остановки: 1. HTTP-сервер -> 2-3. Сканер и воркеры -> 4. HTTP-клиент и пул БД
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("server forced to shutdown", slog.Any("error", err))
	}

	posWorker.Stop(shutdownCtx)
	pushClient.Close()
	pool.Close()

	logger.Info("service exited cleanly")
	return nil
}
