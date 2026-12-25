// Package router wires every feature to its routes and background jobs.
package router

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"temu.in/backend/internal/account"
	"temu.in/backend/internal/admin"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/calendar"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/config"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/health"
	"temu.in/backend/internal/inbox"
	"temu.in/backend/internal/ledger"
	"temu.in/backend/internal/live"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/promo"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/report"
	"temu.in/backend/internal/review"
	"temu.in/backend/internal/secretbox"
	"temu.in/backend/internal/site"
	"temu.in/backend/internal/storage"
	"temu.in/backend/internal/telemetry"
	"temu.in/backend/internal/worker"
	"temu.in/backend/openapi"
)

// Router holds one instance of every service.
type Router struct {
	engine *gin.Engine
	cfg    *config.Config
	db     *gorm.DB
	cache  *redis.Client

	accounts *auth.Service
	limits   *ratelimit.Limiter
	catalog  *catalog.Service
	photos   *catalog.Photos
	slots    *availability.Service
	outbox   *notification.Outbox
	payments *payment.Service
	bookings *booking.Service
	reports  *report.Service
	reviews  *review.Service
	ledger   *ledger.Service
	mailer   *notification.Worker
	whatsapp *notification.Worker // nil when it is off
	live     *live.Hub
}

// New builds every service. metrics may be nil.
func New(engine *gin.Engine, cfg *config.Config, db *gorm.DB, cache *redis.Client, metrics *telemetry.Metrics) (*Router, error) {
	if metrics == nil {
		metrics = telemetry.NewMetrics()
	}
	store, err := storage.NewS3(storage.S3Config{
		Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket, AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey,
		CreateBucket: cfg.Development(),
	})
	if err != nil {
		return nil, err
	}
	gateway := payment.NewMidtransProvider(payment.MidtransConfig{
		ServerKey:     cfg.MidtransServerKey,
		SignatureKeys: []string{cfg.MidtransSignatureKey, cfg.MidtransSignatureKeyPrevious},
		BaseURL:       cfg.MidtransBaseURL,
		HTTPClient:    metrics.Client("midtrans", 15*time.Second),
	})
	hold := cfg.BookingHold
	if hold <= 0 {
		hold = 30 * time.Minute
	}
	r := &Router{engine: engine, cfg: cfg, db: db, cache: cache}
	r.outbox = notification.NewOutbox(cfg.FrontendBaseURL)
	r.outbox.WhatsApp = cfg.WhatsAppToken != ""
	r.mailer = notification.NewWorker(notification.NewRepository(db), emailSender(cfg, metrics), notification.WorkerConfig{})
	if r.outbox.WhatsApp {
		r.whatsapp = notification.NewWhatsAppWorker(db, &notification.WhatsApp{BaseURL: cfg.WhatsAppBaseURL, Token: cfg.WhatsAppToken, PhoneNumberID: cfg.WhatsAppPhoneNumberID,
			Template: cfg.WhatsAppTemplate, HTTPClient: metrics.Client("whatsapp", 10*time.Second)}, notification.WorkerConfig{})
	}
	r.limits = ratelimit.New(cache)
	box, err := secretbox.New(cfg.DataEncryptionKey, cfg.DataEncryptionKeyPrevious)
	if err != nil {
		return nil, fmt.Errorf("DATA_ENCRYPTION_KEY: %w", err)
	}
	var google *auth.GoogleConfig
	if cfg.GoogleClientID != "" {
		google = &auth.GoogleConfig{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret, AuthURL: cfg.GoogleAuthURL, TokenURL: cfg.GoogleTokenURL,
			RedirectURL: cfg.FrontendBaseURL + "/api/auth/google/callback", HTTPClient: metrics.Client("google", 10*time.Second)}
	}
	r.accounts = auth.NewService(db, r.outbox, auth.Config{Secret: cfg.JWTSecret, AccessTTL: cfg.AccessTokenTTL, RefreshTTL: cfg.RefreshTokenTTL, Box: box,
		AdminTwoFactor: !cfg.Development(), Google: google})
	r.catalog = catalog.NewService(db, r.outbox)
	r.photos = catalog.NewPhotos(db, store)
	r.slots = availability.NewService(db)
	books := &ledger.Ledger{FeeBPS: int(math.Round(cfg.PlatformFeePercent * 100))}
	r.payments = payment.NewService(db, gateway, r.outbox, cfg.FrontendBaseURL).WithLedger(books)
	r.ledger = ledger.NewService(db, box, r.outbox, books)
	r.bookings = booking.NewService(db, r.slots, r.payments, r.outbox, hold)
	r.reports = report.NewService(db)
	r.reviews = review.NewService(db, r.outbox)
	r.live = live.NewHub(cfg.DatabaseURL)
	return r, nil
}

// emailSender builds the configured provider. A provider that cannot be built
// yields nil: the outbox keeps the messages and records why they are not sent.
func emailSender(cfg *config.Config, metrics *telemetry.Metrics) notification.EmailSender {
	from := notification.Sender{Address: cfg.EmailFrom, Name: cfg.EmailFromName, ReplyTo: cfg.SupportEmail}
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
		sender := notification.NewSendGridProvider(cfg.SendGridAPIKey, from)
		sender.HTTPClient = metrics.Client("sendgrid", 10*time.Second)
		return sender
	}
}

// Jobs lists the periodic work of an API process.
func (r *Router) Jobs() []worker.Job {
	jobs := []worker.Job{
		{Name: "notifications", Interval: 5 * time.Second, Timeout: 5 * time.Minute, Run: r.mailer.ProcessOnce},
		{Name: "reminders", Interval: time.Minute, Run: func(ctx context.Context) error {
			db, now := r.db.WithContext(ctx), time.Now()
			return errors.Join(r.outbox.EnqueueReminders(db, now), r.outbox.EnqueuePaymentReminders(db, now))
		}},
		{Name: "expire-holds", Interval: 15 * time.Second, Timeout: 5 * time.Minute, Run: r.bookings.ExpireHolds},
		{Name: "waitlist", Interval: 30 * time.Second, Timeout: 5 * time.Minute, Run: r.bookings.OfferFreeTimes},
		{Name: "reconcile-payments", Interval: 30 * time.Second, Timeout: 5 * time.Minute, Run: r.payments.Reconcile},
		{Name: "refunds", Interval: 15 * time.Second, Timeout: 5 * time.Minute, Run: r.payments.ProcessRefunds},
		{Name: "booking-housekeeping", Interval: 10 * time.Minute, Run: r.bookings.Housekeep},
		{Name: "reseal-secrets", Interval: 6 * time.Hour, Run: func(ctx context.Context) error {
			return errors.Join(r.accounts.Reseal(ctx), r.ledger.Reseal(ctx))
		}},
		{Name: "session-housekeeping", Interval: time.Hour, Run: r.accounts.Housekeep},
	}
	if r.whatsapp != nil {
		jobs = append(jobs, worker.Job{Name: "whatsapp", Interval: 10 * time.Second, Timeout: 5 * time.Minute, Run: r.whatsapp.ProcessOnce})
	} else {
		jobs = append(jobs, worker.Job{Name: "whatsapp-off", Interval: time.Hour, Run: func(ctx context.Context) error {
			return notification.CloseChannel(ctx, r.db, models.NotificationChannelWhatsApp)
		}})
	}
	return jobs
}

// Services lists the work that runs as long as the process.
func (r *Router) Services() []worker.Service {
	return []worker.Service{{Name: "live-availability", Run: r.live.Listen}}
}

func (r *Router) RegisterAll() {
	api := r.engine.Group("/api")
	private := api.Group("/", r.accounts.Middleware(), audit.Middleware(r.db))
	adminOnly := private.Group("/admin", auth.RequireRole(models.RoleAdmin))

	r.registerHealth()
	api.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", openapi.Spec)
	})
	// What this installation offers. The app hides the rest.
	features := gin.H{"google_sign_in": r.cfg.GoogleClientID != "", "whatsapp_reminders": r.outbox.WhatsApp, "support_email": r.cfg.SupportEmail}
	api.POST("/client-errors", telemetry.ClientErrors(r.limits))
	api.GET("/features", func(c *gin.Context) { c.JSON(http.StatusOK, features) })
	site.NewHandlers(r.db, r.cfg.FrontendBaseURL, r.cfg.SearchIndexing).Register(api)
	auth.NewHandler(r.accounts, r.limits, !r.cfg.Development()).RegisterRoutes(api.Group("/auth"))
	account.NewHandlers(account.NewService(r.db, r.accounts, r.outbox, r.photos), r.limits).Register(private)
	catalog.NewHandlers(r.catalog, r.photos, r.limits).Register(api, private)
	availability.NewHandlers(r.slots, r.catalog, r.catalog).Register(api, private)
	live.NewHandlers(r.live, r.catalog).Register(api)
	review.NewHandlers(r.reviews, r.catalog).Register(api, private, adminOnly)
	booking.NewHandlers(r.bookings, r.catalog, r.limits).Register(private)
	promo.NewHandlers(promo.NewService(r.db), r.catalog, r.limits).Register(private, adminOnly)
	report.NewHandlers(r.reports, r.catalog).Register(private, adminOnly)
	ledger.NewHandlers(r.ledger, r.catalog, r.limits).Register(private, adminOnly)
	inbox.NewHandlers(r.db).Register(private)
	calendar.NewHandlers(calendar.NewService(r.db, r.cfg.FrontendBaseURL)).Register(api, private)
	payments := payment.NewHandlers(r.payments)
	payments.RegisterWebhook(api)
	payments.RegisterAdmin(adminOnly)
	admin.NewHandlers(admin.NewService(r.db, r.accounts, r.outbox), r.catalog).Register(adminOnly)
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
