package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/config"
	"smart-balcony-farming/internal/db"
	httpapi "smart-balcony-farming/internal/httpapi"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration error", "component", "config", "error", err)
		os.Exit(1)
	}
	adminAuth, err := httpapi.NewAdminAuth(cfg.AdminUsername, cfg.AdminPasswordHash, httpapi.AdminSessionTTL)
	if err != nil {
		logger.Error("administrator authentication configuration error", "component", "auth", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	postgres, err := db.Open(ctx, cfg.DatabaseURL)
	// Normal startup is allowed to run without PostgreSQL: /ready reports its status.
	if err != nil {
		logger.Warn("PostgreSQL unavailable; server will start and readiness will report unavailable",
			"component", "postgres")
	}

	var repository app.DeviceRepository
	var readiness httpapi.Readiness
	var telemetryRepository app.MessageRepository
	var controlRepository app.ControlRepository
	var managementService *app.ManagementService
	if postgres != nil {
		repository = postgres
		readiness = postgres
		telemetryRepository = postgres
		controlRepository = postgres
		managementService = app.NewManagementService(postgres)
	} else {
		repository = db.NewMemoryDevices()
	}

	deviceService := app.NewDeviceService(repository)
	var telemetryService *app.TelemetryService
	var controlService *app.ControlService
	if telemetryRepository != nil {
		telemetryService = app.NewTelemetryService(telemetryRepository)
		controlService = app.NewControlService(controlRepository)
	}
	handler := httpapi.NewMux(&httpapi.Server{
		DeviceService: deviceService,
		Telemetry:     telemetryService,
		Control:       controlService,
		Management:    managementService,
		AdminAuth:     adminAuth,
		Readiness:     readiness,
		Logger:        logger,
	})

	server := &http.Server{
		Addr:         cfg.HTTPAddress,
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
	}

	go func() {
		logger.Info("HTTP server starting", "component", "http", "address", cfg.HTTPAddress)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server stopped", "component", "http")
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP server shutdown failed", "component", "http")
	}
	if postgres != nil {
		postgres.Close()
	}
}
