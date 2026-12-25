// Package config reads the environment. backend/.env.example documents every
// variable.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"

	"temu.in/backend/internal/logging"
)

type Config struct {
	AppEnv      string `env:"APP_ENV,notEmpty"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	Port        int    `env:"PORT" envDefault:"8080"`
	DatabaseURL string `env:"DATABASE_URL,notEmpty"`
	RedisURL    string `env:"REDIS_URL,notEmpty"`
	// FrontendBaseURL is the public origin of the web app.
	FrontendBaseURL string `env:"FRONTEND_BASE_URL" envDefault:"http://localhost:5173"`
	// SearchIndexing is switched off for test installations, so that search
	// engines ignore them.
	SearchIndexing bool     `env:"SEARCH_INDEXING" envDefault:"true"`
	AllowedOrigins []string `env:"ALLOWED_ORIGINS" envSeparator:"," envDefault:"http://localhost:5173"`
	// TrustedProxies are the addresses (IP or CIDR) that may set
	// X-Forwarded-For. Empty trusts nobody: the peer address is the client.
	TrustedProxies []string `env:"TRUSTED_PROXIES" envSeparator:","`

	JWTSecret       string        `env:"JWT_SECRET,notEmpty"`
	AccessTokenTTL  time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"15m"`
	RefreshTokenTTL time.Duration `env:"REFRESH_TOKEN_TTL" envDefault:"168h"`
	// DataEncryptionKey protects values that must be readable again, such as the
	// secrets of authenticator apps. The previous key still reads old values.
	DataEncryptionKey         string        `env:"DATA_ENCRYPTION_KEY,notEmpty"`
	DataEncryptionKeyPrevious string        `env:"DATA_ENCRYPTION_KEY_PREVIOUS"`
	RateLimitRequests         int           `env:"RATE_LIMIT_REQUESTS" envDefault:"300"`
	RateLimitWindow           time.Duration `env:"RATE_LIMIT_WINDOW" envDefault:"1m"`

	// MetricsAddr is where Prometheus reads metrics, for example ":9090". The port
	// must not be public. Empty switches it off.
	MetricsAddr string `env:"METRICS_ADDR"`
	// TracesEndpoint is an OpenTelemetry collector (OTLP over HTTP). Empty switches
	// tracing off. TraceShare is the part of requests that is traced.
	TracesEndpoint string  `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	TraceShare     float64 `env:"TRACE_SHARE" envDefault:"0.1"`
	// SentryDSN is where errors of the API and the web app are reported.
	SentryDSN string `env:"SENTRY_DSN"`
	// Release names the running version in error reports.
	Release string `env:"APP_RELEASE" envDefault:"dev"`

	// BookingHold is how long an unpaid booking keeps its slot.
	BookingHold time.Duration `env:"BOOKING_HOLD" envDefault:"30m"`

	// PlatformFeePercent is what Temu.in keeps of the price of an online booking.
	// A change counts for bookings paid from then on.
	PlatformFeePercent float64 `env:"PLATFORM_FEE_PERCENT" envDefault:"0"`

	MidtransBaseURL   string `env:"MIDTRANS_BASE_URL" envDefault:"https://api.sandbox.midtrans.com"`
	MidtransServerKey string `env:"MIDTRANS_SERVER_KEY"`
	// MidtransSignatureKey verifies webhooks. Midtrans signs with a dedicated
	// Signature Secret Key since 28 October 2026, not with the Server Key.
	MidtransSignatureKey         string `env:"MIDTRANS_SIGNATURE_KEY"`
	MidtransSignatureKeyPrevious string `env:"MIDTRANS_SIGNATURE_KEY_PREVIOUS"`

	// Signing in with Google is off without a client ID.
	GoogleClientID     string `env:"GOOGLE_CLIENT_ID"`
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET"`
	// The addresses change only in development, for the fake server.
	GoogleAuthURL  string `env:"GOOGLE_AUTH_URL" envDefault:"https://accounts.google.com/o/oauth2/v2/auth"`
	GoogleTokenURL string `env:"GOOGLE_TOKEN_URL" envDefault:"https://oauth2.googleapis.com/token"`

	// Reminders on WhatsApp are off without a token.
	WhatsAppToken         string `env:"WHATSAPP_ACCESS_TOKEN"`
	WhatsAppPhoneNumberID string `env:"WHATSAPP_PHONE_NUMBER_ID"`
	WhatsAppTemplate      string `env:"WHATSAPP_TEMPLATE" envDefault:"temu_in_pengingat_janji"`
	WhatsAppBaseURL       string `env:"WHATSAPP_BASE_URL" envDefault:"https://graph.facebook.com/v26.0"`

	// EmailProvider selects the EmailSender: "sendgrid" or "smtp".
	EmailProvider string `env:"EMAIL_PROVIDER" envDefault:"sendgrid"`
	EmailFrom     string `env:"EMAIL_FROM" envDefault:"no-reply@temu.in"`
	EmailFromName string `env:"EMAIL_FROM_NAME" envDefault:"Temu.in"`
	// SupportEmail is where people get an answer: it is shown in the app, and
	// replies to our emails go there.
	SupportEmail   string `env:"SUPPORT_EMAIL"`
	SendGridAPIKey string `env:"SENDGRID_API_KEY"`
	SMTPHost       string `env:"SMTP_HOST"`
	SMTPPort       int    `env:"SMTP_PORT" envDefault:"587"`
	SMTPUsername   string `env:"SMTP_USERNAME"`
	SMTPPassword   string `env:"SMTP_PASSWORD"`
	SMTPTLS        string `env:"SMTP_TLS" envDefault:"starttls"`

	// Uploaded photos go to an S3-compatible bucket.
	S3Endpoint  string `env:"S3_ENDPOINT"`
	S3Region    string `env:"S3_REGION" envDefault:"us-east-1"`
	S3Bucket    string `env:"S3_BUCKET" envDefault:"temu-in"`
	S3AccessKey string `env:"S3_ACCESS_KEY"`
	S3SecretKey string `env:"S3_SECRET_KEY"`
}

// Development reports whether relaxed local defaults are acceptable. Any other
// environment name, including an unknown one, gets production rules.
func (c *Config) Development() bool { return logging.IsDevEnv(c.AppEnv) }

// Load reads and validates the environment.
func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("parse env: %w", err)
	}
	cfg.FrontendBaseURL = strings.TrimRight(strings.TrimSpace(cfg.FrontendBaseURL), "/")
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

const minSecretLength = 32

// placeholders mark a value nobody replaced.
var placeholders = []string{"change-me", "changeme", "example", "development", "do-not-reuse", "placeholder", "local-", "fake-", "your-", "secret-key", "password"}

func looksDefault(value string) bool {
	lower := strings.ToLower(value)
	for _, p := range placeholders {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// publicHTTPS explains why a URL is not usable by the public, or returns "".
func publicHTTPS(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case raw == "" || err != nil || u.Host == "":
		return "is not a URL"
	case u.Scheme != "https":
		return "must use https"
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") || (ip != nil && (ip.IsLoopback() || ip.IsPrivate())) {
		return "points to a local address"
	}
	return ""
}

// Validate refuses settings that are unsafe outside development. It reports
// every problem at once, by variable name and never by value.
func (c *Config) Validate() error {
	var problems []error
	add := func(variable, problem string) { problems = append(problems, fmt.Errorf("%s %s", variable, problem)) }

	for _, p := range c.TrustedProxies {
		if _, _, err := net.ParseCIDR(p); err != nil && net.ParseIP(p) == nil {
			add("TRUSTED_PROXIES", "contains an entry that is neither an IP address nor a CIDR range")
		}
		if p == "0.0.0.0/0" || p == "::/0" {
			add("TRUSTED_PROXIES", "must not trust every address")
		}
	}
	if c.BookingHold < 5*time.Minute || c.BookingHold > 24*time.Hour {
		add("BOOKING_HOLD", "must be between 5m and 24h")
	}
	if c.TraceShare < 0 || c.TraceShare > 1 {
		add("TRACE_SHARE", "must be between 0 and 1")
	}
	if c.PlatformFeePercent < 0 || c.PlatformFeePercent > 50 {
		add("PLATFORM_FEE_PERCENT", "must be between 0 and 50")
	}
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") {
		add("GOOGLE_CLIENT_ID", "and GOOGLE_CLIENT_SECRET must both be set, or neither")
	}
	if (c.WhatsAppToken == "") != (c.WhatsAppPhoneNumberID == "") {
		add("WHATSAPP_ACCESS_TOKEN", "and WHATSAPP_PHONE_NUMBER_ID must both be set, or neither")
	}
	if c.Development() {
		return wrap(problems)
	}
	if c.WhatsAppToken != "" && !strings.HasPrefix(c.WhatsAppBaseURL, "https://graph.facebook.com/v") {
		add("WHATSAPP_BASE_URL", "must be Meta's own")
	}
	if c.GoogleClientID != "" && (!strings.HasPrefix(c.GoogleAuthURL, "https://accounts.google.com/") || !strings.HasPrefix(c.GoogleTokenURL, "https://oauth2.googleapis.com/")) {
		add("GOOGLE_AUTH_URL", "and GOOGLE_TOKEN_URL must be Google's own; leave them out")
	}

	for variable, value := range map[string]string{"JWT_SECRET": c.JWTSecret, "DATA_ENCRYPTION_KEY": c.DataEncryptionKey} {
		switch {
		case len(value) < minSecretLength:
			add(variable, fmt.Sprintf("must have at least %d characters (openssl rand -base64 48)", minSecretLength))
		case looksDefault(value) || strings.Count(value, value[:1]) > len(value)/2:
			add(variable, "looks like a default value (openssl rand -base64 48)")
		}
	}
	if c.DataEncryptionKey == c.JWTSecret {
		add("DATA_ENCRYPTION_KEY", "must differ from JWT_SECRET")
	}
	for variable, raw := range map[string]string{"DATABASE_URL": c.DatabaseURL, "REDIS_URL": c.RedisURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			add(variable, "is not a URL")
			continue
		}
		password, _ := u.User.Password()
		if password == "" || password == "postgres" || password == "redis" || looksDefault(password) {
			add(variable, "needs a real password")
		}
	}

	if problem := publicHTTPS(c.FrontendBaseURL); problem != "" {
		add("FRONTEND_BASE_URL", problem)
	}
	if len(c.AllowedOrigins) == 0 {
		add("ALLOWED_ORIGINS", "is empty")
	}
	for _, origin := range c.AllowedOrigins {
		if strings.Contains(origin, "*") {
			add("ALLOWED_ORIGINS", "must not contain a wildcard")
		} else if problem := publicHTTPS(strings.TrimSpace(origin)); problem != "" {
			add("ALLOWED_ORIGINS", "has an entry that "+problem)
		}
	}

	if problem := publicHTTPS(c.MidtransBaseURL); problem != "" {
		add("MIDTRANS_BASE_URL", problem)
	}
	if strings.EqualFold(c.AppEnv, "production") && strings.Contains(c.MidtransBaseURL, "sandbox") {
		add("MIDTRANS_BASE_URL", "still points to the sandbox")
	}
	if c.MidtransServerKey == "" || looksDefault(c.MidtransServerKey) {
		add("MIDTRANS_SERVER_KEY", "is missing")
	}
	if c.MidtransSignatureKey == "" || looksDefault(c.MidtransSignatureKey) {
		add("MIDTRANS_SIGNATURE_KEY", "is missing (the Signature Secret Key, which is not the Server Key)")
	} else if c.MidtransSignatureKey == c.MidtransServerKey {
		add("MIDTRANS_SIGNATURE_KEY", "is the Server Key; copy the Signature Secret Key instead")
	}

	if _, err := mail.ParseAddress(c.EmailFrom); err != nil {
		add("EMAIL_FROM", "is not an email address")
	}
	if _, err := mail.ParseAddress(c.SupportEmail); err != nil {
		add("SUPPORT_EMAIL", "is missing; people need somebody to ask about their money")
	}
	switch c.EmailProvider {
	case "sendgrid":
		if c.SendGridAPIKey == "" || looksDefault(c.SendGridAPIKey) {
			add("SENDGRID_API_KEY", "is missing")
		}
	case "smtp":
		if c.SMTPHost == "" {
			add("SMTP_HOST", "is missing")
		}
		if c.SMTPTLS != "starttls" && c.SMTPTLS != "tls" {
			add("SMTP_TLS", "must be starttls or tls")
		}
	default:
		add("EMAIL_PROVIDER", `must be "sendgrid" or "smtp"`)
	}

	// The endpoint may be on the private network, so http is allowed here.
	if u, err := url.Parse(c.S3Endpoint); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		add("S3_ENDPOINT", "is not a URL")
	}
	if c.S3Bucket == "" {
		add("S3_BUCKET", "is empty")
	}
	if c.S3AccessKey == "" || c.S3SecretKey == "" || looksDefault(c.S3SecretKey) {
		add("S3_ACCESS_KEY and S3_SECRET_KEY", "are missing")
	}
	return wrap(problems)
}

func wrap(problems []error) error {
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("invalid configuration:\n%w", errors.Join(problems...))
}
