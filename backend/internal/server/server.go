// Package server runs one API process: HTTP, background jobs and shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/cache"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/config"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/middleware"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/router"
	"temu.in/backend/internal/seeder"
	"temu.in/backend/internal/worker"
)

const (
	maxBody = 1 << 20
	// shutdownTimeout bounds how long open requests and running jobs may take
	// after SIGTERM. Compose must allow more (stop_grace_period).
	shutdownTimeout = 25 * time.Second
)

// Run serves until SIGTERM or SIGINT, then lets open requests and running jobs
// finish.
func Run(cfg *config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer db.Close()
	if err := db.RunMigrations(); err != nil {
		return err
	}
	if err := seeder.SeedAdmin(db.DB); err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	// Redis only backs shared rate limits; the API works without it.
	client, err := cache.NewClient(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer client.Close()

	engine, app, err := build(cfg, db.DB, client)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return serve(ctx, listener, engine, app.Jobs(), app.Services())
}

// serve runs the HTTP server and the jobs until ctx ends.
func serve(ctx context.Context, listener net.Listener, handler http.Handler, jobs []worker.Job, services []worker.Service) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	var background worker.Group
	background.Add(jobs...)
	background.AddServices(services...)
	jobCtx, stopJobs := context.WithCancel(context.WithoutCancel(ctx))
	defer stopJobs()
	background.Start(jobCtx)

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()
	slog.Info("API is listening", "addr", listener.Addr().String())
	select {
	case err := <-failed:
		stopJobs()
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	deadline, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	stopJobs() // no new runs; the current ones may finish. Live streams end now.
	err := srv.Shutdown(deadline)
	done := make(chan struct{})
	go func() { background.Wait(); close(done) }()
	select {
	case <-done:
	case <-deadline.Done():
		err = errors.Join(err, errors.New("background jobs did not finish in time"))
	}
	slog.Info("stopped", "error", err)
	return err
}

// build assembles the engine with its middleware and routes.
func build(cfg *config.Config, db *gorm.DB, client *redis.Client) (*gin.Engine, *router.Router, error) {
	if !cfg.Development() {
		gin.SetMode(gin.ReleaseMode)
	}
	engine := gin.New()
	// The default trusts every peer, so any client could choose its address.
	if err := engine.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, nil, fmt.Errorf("trusted proxies: %w", err)
	}
	engine.Use(
		middleware.RequestID(),
		middleware.AccessLog(slog.Default()),
		gin.CustomRecovery(func(c *gin.Context, err any) {
			// debug.Stack runs inside the recovery callback, so it is the panicking goroutine's stack.
			slog.Error("panic recovered", "error", fmt.Sprint(err), "stack", string(debug.Stack()),
				"request_id", middleware.RequestIDFromGin(c), "method", c.Request.Method, "path", c.Request.URL.Path)
			apierr.Respond(c, apierr.Internal)
		}),
		middleware.SecurityHeaders(!cfg.Development()),
		cors.New(cors.Config{
			AllowOrigins:     cfg.AllowedOrigins,
			AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "Idempotency-Key", middleware.RequestIDHeader},
			ExposeHeaders:    []string{middleware.RequestIDHeader, "Retry-After"},
			AllowCredentials: true,
			MaxAge:           12 * time.Hour,
		}),
		middleware.CleanInput(),
		// A little more than the file itself, for the multipart framing.
		middleware.BodyLimit(maxBody, map[string]int64{catalog.PhotoPath: catalog.MaxPhotoBytes + 64<<10}),
	)
	limits := ratelimit.New(client)
	engine.Use(limits.PerIP(ratelimit.Rule{Name: "ip", Limit: cfg.RateLimitRequests, Window: cfg.RateLimitWindow}, unlimited))
	engine.NoRoute(func(c *gin.Context) { apierr.Respond(c, apierr.NotFound) })

	app, err := router.New(engine, cfg, db, client)
	if err != nil {
		return nil, nil, err
	}
	app.RegisterAll()
	return engine, app, nil
}

// unlimited exempts probes, and Midtrans: all its notifications come from a few
// addresses, and a dropped one delays somebody's booking.
func unlimited(r *http.Request) bool {
	if r.URL.Path == "/api/payments/webhook" {
		return true
	}
	for _, prefix := range middleware.HealthPathPrefixes {
		if strings.HasPrefix(r.URL.Path, prefix) {
			return true
		}
	}
	return false
}
