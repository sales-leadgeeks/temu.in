package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/joho/godotenv"

	"temu.in/backend/internal/config"
	"temu.in/backend/internal/logging"
	"temu.in/backend/internal/server"
	"temu.in/backend/internal/telemetry"
)

func main() {
	// The image has no shell and no curl, so the binary checks itself:
	// /bin/api healthcheck
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	// Reads the settings, reports everything that is wrong with them, and stops:
	// /bin/api check
	checkOnly := len(os.Args) == 2 && os.Args[1] == "check"
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		// APP_ENV is unknown until config loads, so fall back to JSON.
		logging.New("", "info").Error("failed to load configuration", "error", err)
		os.Exit(1)
	}
	if checkOnly {
		return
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

func healthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/health/ready")
	if err != nil {
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
