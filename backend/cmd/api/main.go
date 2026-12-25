package main

import (
	"log/slog"
	"os"

	"github.com/joho/godotenv"

	"temu.in/backend/internal/config"
	"temu.in/backend/internal/logging"
	"temu.in/backend/internal/server"
	"temu.in/backend/internal/telemetry"
)

func main() {
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		// APP_ENV is unknown until config loads, so fall back to JSON.
		logging.New("", "info").Error("failed to load configuration", "error", err)
		os.Exit(1)
	}
	logger := logging.New(cfg.AppEnv, cfg.LogLevel)
	if cfg.SentryDSN != "" {
		finish, err := telemetry.StartSentry(cfg.SentryDSN, cfg.AppEnv, cfg.Release)
		if err != nil {
			logger.Error("error reports are off", "error", err)
		} else {
			defer finish()
			logger = slog.New(telemetry.SentryHandler{Handler: logger.Handler()})
		}
	}
	slog.SetDefault(logger)

	if err := server.Run(cfg); err != nil {
		slog.Error("server exited with error", "error", err)
		if cfg.SentryDSN != "" {
			telemetry.Flush()
		}
		os.Exit(1)
	}
}
