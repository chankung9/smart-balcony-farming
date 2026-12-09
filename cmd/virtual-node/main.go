package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"smart-balcony-farming/internal/virtualnode"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	baseURL := strings.TrimSpace(os.Getenv("BACKEND_URL"))
	deviceID := strings.TrimSpace(os.Getenv("DEVICE_ID"))
	token := os.Getenv("DEVICE_TOKEN")
	dataDirectory := strings.TrimSpace(os.Getenv("NODE_DATA_DIR"))
	if dataDirectory == "" {
		dataDirectory = "./node-data"
	}
	steps, err := integerEnv("NODE_STEPS", 0)
	if err != nil || steps < 0 {
		logger.Error("invalid node steps; NODE_STEPS must be a nonnegative integer")
		os.Exit(2)
	}
	delaySeconds, err := integerEnv("NODE_STEP_DELAY_SECONDS", 1)
	if err != nil || delaySeconds < 0 {
		logger.Error("invalid node step delay; NODE_STEP_DELAY_SECONDS must be nonnegative")
		os.Exit(2)
	}
	var startAt time.Time
	if start := strings.TrimSpace(os.Getenv("NODE_START_AT")); start != "" {
		startAt, err = time.Parse(time.RFC3339, start)
		if err != nil {
			logger.Error("invalid node logical start; NODE_START_AT must be RFC3339")
			os.Exit(2)
		}
	}
	node, err := virtualnode.New(virtualnode.Options{
		Client:        virtualnode.APIClient{BaseURL: baseURL, DeviceID: deviceID, Token: token},
		DataDirectory: dataDirectory,
		StartAt:       startAt,
		OnError: func(err error) {
			logger.Error("virtual node operation failed", "error", err)
		},
		OnInterval: func(result virtualnode.IntervalResult) {
			logger.Info("autonomous interval completed",
				"step", result.Step, "logical_time", result.Timestamp,
				"policy_revision", result.ActiveRevision,
				"requested_water_l", result.RequestedWaterL,
				"actual_delivered_water_l", result.DeliveredWaterL,
				"soil_water_content", result.WaterBalance.VWC)
		},
	})
	if err != nil {
		logger.Error("virtual node initialization failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := node.Close(); err != nil {
			logger.Error("virtual node shutdown failed", "error", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := node.Run(ctx, steps, time.Duration(delaySeconds)*time.Second); err != nil && err != context.Canceled {
		logger.Error("virtual node stopped", "error", err)
		os.Exit(1)
	}
}

func integerEnv(name string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	return parsed, nil
}
