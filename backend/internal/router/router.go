// Package router wires every feature to its routes and background jobs.
package router

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"temu.in/backend/internal/admin"
	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/config"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/favorite"
	"temu.in/backend/internal/health"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/provider"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/review"
	"temu.in/backend/internal/service"
	"temu.in/backend/internal/user"
	"temu.in/backend/internal/worker"
	"temu.in/backend/openapi"
)

// Router holds one instance of every service.
type Router struct {
	engine *gin.Engine
	cfg    *config.Config
	db     *gorm.DB
	cache  *redis.Client

	users     *user.Repository
	accounts  *auth.Service
	limits    *ratelimit.Limiter
	providers provider.Service
	catalog   service.Service
	slots     *availability.Service
	outbox    *notification.Outbox
	payments  *payment.Service
	bookings  *booking.Service
	mailer    *notification.Worker
}

func New(engine *gin.Engine, cfg *config.Config, db *gorm.DB, cache *redis.Client) *Router {
	r := &Router{
		engine: engine, cfg: cfg, db: db, cache: cache,
		users:     user.NewRepository(db),
		providers: provider.NewService(provider.NewRepository(db)),
		catalog:   service.NewService(service.NewRepository(db)),
		slots:     availability.NewService(availability.NewRepository(db)),
		outbox:    notification.NewOutbox(cfg.FrontendBaseURL),
		mailer:    notification.NewWorker(notification.NewRepository(db), emailSender(cfg), notification.WorkerConfig{}),
	}
	r.limits = ratelimit.New(cache)
	r.accounts = auth.NewService(db, r.outbox, auth.Config{Secret: cfg.JWTSecret, AccessTTL: cfg.AccessTokenTTL, RefreshTTL: cfg.RefreshTokenTTL})
	gateway := payment.NewMidtransProvider(payment.MidtransConfig{
		ServerKey:     cfg.MidtransServerKey,
		SignatureKeys: []string{cfg.MidtransSignatureKey, cfg.MidtransSignatureKeyPrevious},
		BaseURL:       cfg.MidtransBaseURL,
	})
	r.payments = payment.NewService(db, gateway, r.outbox, cfg.FrontendBaseURL)
	hold := cfg.BookingHold
	if hold <= 0 {
		hold = 30 * time.Minute
	}
	r.bookings = booking.NewService(db, r.slots, r.payments, r.outbox, hold)
	return r
}

// emailSender builds the configured provider. A provider that cannot be built
// yields nil: the outbox keeps the messages and records why they are not sent.
func emailSender(cfg *config.Config) notification.EmailSender {
	from := notification.Sender{Address: cfg.EmailFrom, Name: cfg.EmailFromName}
	switch cfg.EmailProvider {
	case "smtp":
		sender, err := notification.NewSMTPProvider(notification.SMTPConfig{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, TLS: cfg.SMTPTLS, From: from,
		})
		if err != nil {
			slog.Error("email delivery is disabled", "provider", cfg.EmailProvider, "error", err)
			return nil
		}
		return sender
	default:
		return notification.NewSendGridProvider(cfg.SendGridAPIKey, from)
	}
}

// Jobs lists the periodic work of an API process.
func (r *Router) Jobs() []worker.Job {
	return []worker.Job{
		{Name: "notifications", Interval: 5 * time.Second, Timeout: 5 * time.Minute, Run: r.mailer.ProcessOnce},
		{Name: "reminders", Interval: time.Minute, Run: func(ctx context.Context) error {
			return r.outbox.EnqueueReminders(r.db.WithContext(ctx), time.Now())
		}},
		{Name: "expire-holds", Interval: 15 * time.Second, Timeout: 5 * time.Minute, Run: r.bookings.ExpireHolds},
		{Name: "reconcile-payments", Interval: 30 * time.Second, Timeout: 5 * time.Minute, Run: r.payments.Reconcile},
		{Name: "refunds", Interval: 15 * time.Second, Timeout: 5 * time.Minute, Run: r.payments.ProcessRefunds},
		{Name: "booking-housekeeping", Interval: 10 * time.Minute, Run: r.bookings.Housekeep},
		{Name: "session-housekeeping", Interval: time.Hour, Run: r.accounts.Housekeep},
	}
}

func (r *Router) RegisterAll() {
	api := r.engine.Group("/api")
	authn := r.accounts.Middleware()
	private := api.Group("/", authn)
	adminOnly := api.Group("/admin", authn, auth.RequireRole("admin"))

	r.registerHealth()
	api.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", openapi.Spec)
	})
	r.registerAuth(api, private)

	provider.NewHandlers(r.providers).Register(api, authn)
	service.NewHandlers(r.catalog, r.providers).Register(api, authn)
	availability.NewHandlers(r.slots, r.providers, r.catalog).Register(api, authn)

	reviews := review.NewHandlers(review.NewService(review.NewRepository(r.db), booking.NewRepository(r.db)))
	reviews.Register(api)
	reviews.RegisterProtected(private)
	favorite.NewHandlers(favorite.NewService(favorite.NewRepository(r.db))).Register(private.Group("/favorites"))

	booking.NewHandlers(r.bookings, r.providers).Register(private)
	payments := payment.NewHandlers(r.payments)
	payments.RegisterWebhook(api)
	payments.RegisterAdmin(adminOnly)
	admin.NewHandler(r.users, audit.NewRepository(r.db)).RegisterRoutes(api, authn)
}

func (r *Router) registerHealth() {
	h := health.NewHandler(health.DefaultTimeout)
	if r.db != nil {
		h.With("postgres", health.PingFunc(database.Pinger(r.db)), true)
	}
	if r.cache != nil {
		h.With("redis", health.PingFunc(func(ctx context.Context) error { return r.cache.Ping(ctx).Err() }), false)
	}
	health.RegisterRoutes(r.engine.Group("/health"), h)
	health.RegisterRoutes(r.engine.Group("/api/health"), h)
}

func (r *Router) registerAuth(api, private *gin.RouterGroup) {
	auth.NewHandler(r.accounts, r.limits, !r.cfg.Development()).RegisterRoutes(api.Group("/auth"))
	private.GET("/me", func(c *gin.Context) {
		claims, ok := auth.RequireClaims(c)
		if !ok {
			return
		}
		u, err := r.users.FindByID(claims.UserID)
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": auth.NewUserDTO(u)})
	})
}
