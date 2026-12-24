package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	AppEnv          string        `env:"APP_ENV,notEmpty"`
	LogLevel        string        `env:"LOG_LEVEL" envDefault:"info"`
	Port            int           `env:"PORT" envDefault:"8080"`
	DatabaseURL     string        `env:"DATABASE_URL,notEmpty"`
	RedisURL        string        `env:"REDIS_URL,notEmpty"`
	JWTSecret       string        `env:"JWT_SECRET,notEmpty"`
	AccessTokenTTL  time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"15m"`
	RefreshTokenTTL time.Duration `env:"REFRESH_TOKEN_TTL" envDefault:"168h"`
	// EmailProvider selects the EmailSender: "sendgrid" or "smtp".
	EmailProvider     string `env:"EMAIL_PROVIDER" envDefault:"sendgrid"`
	EmailFrom         string `env:"EMAIL_FROM" envDefault:"no-reply@temu.in"`
	EmailFromName     string `env:"EMAIL_FROM_NAME" envDefault:"Temu.in"`
	SendGridAPIKey    string `env:"SENDGRID_API_KEY"`
	SMTPHost          string `env:"SMTP_HOST"`
	SMTPPort          int    `env:"SMTP_PORT" envDefault:"587"`
	SMTPUsername      string `env:"SMTP_USERNAME"`
	SMTPPassword      string `env:"SMTP_PASSWORD"`
	SMTPTLS           string `env:"SMTP_TLS" envDefault:"starttls"`
	MidtransServerKey string `env:"MIDTRANS_SERVER_KEY"`
	// MidtransSignatureKey verifies webhooks. Midtrans signs with a dedicated
	// Signature Secret Key since 28 October 2026, not with the Server Key.
	MidtransSignatureKey         string   `env:"MIDTRANS_SIGNATURE_KEY"`
	MidtransSignatureKeyPrevious string   `env:"MIDTRANS_SIGNATURE_KEY_PREVIOUS"`
	MidtransBaseURL              string   `env:"MIDTRANS_BASE_URL" envDefault:"https://api.sandbox.midtrans.com"`
	AllowedOrigins               []string `env:"ALLOWED_ORIGINS" envSeparator:"," envDefault:"http://localhost:5173,http://localhost:3000"`
	RateLimitRequests            int      `env:"RATE_LIMIT_REQUESTS" envDefault:"100"`
	FrontendBaseURL              string   `env:"FRONTEND_BASE_URL" envDefault:"http://localhost:5173"`
	// BookingHold is how long an unpaid booking keeps its slot.
	BookingHold     time.Duration `env:"BOOKING_HOLD" envDefault:"30m"`
	RateLimitWindow time.Duration `env:"RATE_LIMIT_WINDOW" envDefault:"1m"`
}

func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("parse env: %w", err)
	}
	cfg.FrontendBaseURL = strings.TrimRight(strings.TrimSpace(cfg.FrontendBaseURL), "/")

	return cfg, nil
}
