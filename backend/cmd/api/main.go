package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/KiRy6A/Prices_drop_prediction/internal/config"
	"github.com/KiRy6A/Prices_drop_prediction/internal/ml"
	"github.com/KiRy6A/Prices_drop_prediction/internal/repository/postgres"
	"github.com/KiRy6A/Prices_drop_prediction/internal/security"
	"github.com/KiRy6A/Prices_drop_prediction/internal/service"
	transport "github.com/KiRy6A/Prices_drop_prediction/internal/transport/http"
	"github.com/KiRy6A/Prices_drop_prediction/internal/transport/http/handlers"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("config_load_failed", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.Connect(ctx, cfg)
	if err != nil {
		logger.Error("postgres_connect_failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool); err != nil {
		logger.Error("postgres_migrate_failed", "error", err)
		os.Exit(1)
	}
	logger.Info("postgres_ready", "max_analyzed_flights", cfg.MaxAnalyzedFlights)

	userRepo := postgres.NewUserRepo(pool)
	tokenRepo := postgres.NewTokenRepo(pool)
	flightRepo := postgres.NewFlightRepo(pool)
	predictionRepo := postgres.NewPredictionRepo(pool)
	alertRepo := postgres.NewAlertRepo(pool)
	healthRepo := postgres.NewHealthRepo(pool)

	jwtMgr := security.NewTokenManager(
		cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience,
		cfg.AccessTokenTTL, cfg.RefreshTokenTTL,
	)
	mlClient := ml.NewHTTPClient(cfg.MLServiceURL, cfg.InternalAPIKey, cfg.MLRequestTimeout)

	authSvc := service.NewAuthService(userRepo, tokenRepo, jwtMgr)
	accountSvc := service.NewAccountService(userRepo, tokenRepo)
	ticketSvc := service.NewTicketService(flightRepo, predictionRepo, mlClient, cfg.MaxAnalyzedFlights,
		service.WithDefaultHorizon(cfg.DefaultHorizonDays),
		service.WithAllowedHorizons(cfg.AllowedHorizonDays),
	)
	alertSvc := service.NewAlertService(alertRepo, flightRepo, ticketSvc)

	router, err := transport.NewRouter(transport.RouterDeps{
		Config:     cfg,
		Logger:     logger,
		JWTManager: jwtMgr,
		Health:     handlers.NewHealthHandler(healthRepo),
		Auth:       handlers.NewAuthHandler(authSvc),
		Account:    handlers.NewAccountHandler(accountSvc),
		Tickets:    handlers.NewTicketsHandler(ticketSvc),
		Alerts:     handlers.NewAlertsHandler(alertSvc),
		InternalML: handlers.NewInternalMLHandler(ticketSvc),
	})
	if err != nil {
		logger.Error("router_init_failed", "error", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.ServerAddr,
		Handler:           router,
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http_server_starting", "addr", cfg.ServerAddr, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown_signal_received")
	case err := <-errCh:
		if err != nil {
			logger.Error("http_server_error", "error", err)
			os.Exit(1)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http_server_shutdown_failed", "error", err)
		os.Exit(1)
	}
	logger.Info("http_server_stopped")
}
