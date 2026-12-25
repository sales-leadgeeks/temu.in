package config

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("REDIS_URL", "redis://x")
	t.Setenv("JWT_SECRET", "secret")
	t.Setenv("DATA_ENCRYPTION_KEY", "secret")
}

func TestLoadDefaults(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LogLevel != "info" || cfg.FrontendBaseURL != "http://localhost:5173" || cfg.BookingHold != 30*time.Minute || cfg.RefreshTokenTTL != 168*time.Hour {
		t.Errorf("defaults = %+v", cfg)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Errorf("proxies are trusted by default: %v", cfg.TrustedProxies)
	}
	t.Setenv("FRONTEND_BASE_URL", "https://app.example.test/")
	if cfg, err = Load(); err != nil || cfg.FrontendBaseURL != "https://app.example.test" {
		t.Errorf("FrontendBaseURL = %q, %v", cfg.FrontendBaseURL, err)
	}
	t.Setenv("BOOKING_HOLD", "1m")
	if _, err := Load(); err == nil {
		t.Error("a one-minute hold was accepted; the gateway page needs at least five")
	}
}

func production() Config {
	return Config{
		AppEnv: "production", BookingHold: 30 * time.Minute, JWTSecret: rand.Text() + rand.Text(), DataEncryptionKey: rand.Text() + rand.Text(),
		DatabaseURL: "postgres://temu:k3Jx82mQpZ@db:5432/temu", RedisURL: "redis://:v81Kq0sLw2@redis:6379/0",
		FrontendBaseURL: "https://temu.example.com", AllowedOrigins: []string{"https://temu.example.com"}, TrustedProxies: []string{"172.16.0.0/12"},
		MidtransBaseURL: "https://api.midtrans.com", MidtransServerKey: "Mid-server-abc", MidtransSignatureKey: "sigkey-abc",
		EmailProvider: "sendgrid", SendGridAPIKey: "SG.abc", EmailFrom: "no-reply@temu.example.com", SupportEmail: "bantuan@temu.example.com",
		S3Endpoint: "http://10.0.0.5:9000", S3Bucket: "temu", S3AccessKey: "AK1", S3SecretKey: "Zk29fjQwL1",
	}
}

func TestProductionRefusesUnsafeSettings(t *testing.T) {
	good := production()
	if err := good.Validate(); err != nil {
		t.Fatalf("a complete configuration was refused: %v", err)
	}
	for name, tt := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"default secret":      {func(c *Config) { c.JWTSecret = "change-me" }, "JWT_SECRET"},
		"long default secret": {func(c *Config) { c.JWTSecret = "development-only-secret-do-not-reuse" }, "JWT_SECRET"},
		"default data key":    {func(c *Config) { c.DataEncryptionKey = "development-only-secret-do-not-reuse" }, "DATA_ENCRYPTION_KEY"},
		"one key for both":    {func(c *Config) { c.DataEncryptionKey = c.JWTSecret }, "DATA_ENCRYPTION_KEY"},
		"half of WhatsApp":    {func(c *Config) { c.WhatsAppToken = "x" }, "WHATSAPP_ACCESS_TOKEN"},
		"a fake WhatsApp": {func(c *Config) {
			c.WhatsAppToken, c.WhatsAppPhoneNumberID, c.WhatsAppBaseURL = "x", "1", "http://localhost:8092/v26.0"
		}, "WHATSAPP_BASE_URL"},
		"an absurd share": {func(c *Config) { c.TraceShare = 10 }, "TRACE_SHARE"},
		"an absurd fee":   {func(c *Config) { c.PlatformFeePercent = 60 }, "PLATFORM_FEE_PERCENT"},
		"half of Google":  {func(c *Config) { c.GoogleClientID = "x" }, "GOOGLE_CLIENT_ID"},
		"a fake Google": {func(c *Config) {
			c.GoogleClientID, c.GoogleClientSecret, c.GoogleAuthURL = "x", "y", "http://localhost:8091/authorize"
		}, "GOOGLE_AUTH_URL"},
		"repeated secret":     {func(c *Config) { c.JWTSecret = strings.Repeat("a", 40) }, "JWT_SECRET"},
		"default db password": {func(c *Config) { c.DatabaseURL = "postgres://postgres:postgres@db/temu" }, "DATABASE_URL"},
		"open redis":          {func(c *Config) { c.RedisURL = "redis://redis:6379" }, "REDIS_URL"},
		"localhost frontend":  {func(c *Config) { c.FrontendBaseURL = "https://localhost:5173" }, "FRONTEND_BASE_URL"},
		"plain http frontend": {func(c *Config) { c.FrontendBaseURL = "http://temu.example.com" }, "FRONTEND_BASE_URL"},
		"wildcard origin":     {func(c *Config) { c.AllowedOrigins = []string{"*"} }, "ALLOWED_ORIGINS"},
		"subdomain wildcard":  {func(c *Config) { c.AllowedOrigins = []string{"https://*.example.com"} }, "ALLOWED_ORIGINS"},
		"private origin":      {func(c *Config) { c.AllowedOrigins = []string{"https://192.168.1.2"} }, "ALLOWED_ORIGINS"},
		"sandbox gateway":     {func(c *Config) { c.MidtransBaseURL = "https://api.sandbox.midtrans.com" }, "MIDTRANS_BASE_URL"},
		"fake gateway":        {func(c *Config) { c.MidtransBaseURL = "http://midtrans:8090" }, "MIDTRANS_BASE_URL"},
		"no server key":       {func(c *Config) { c.MidtransServerKey = "" }, "MIDTRANS_SERVER_KEY"},
		"no signature key":    {func(c *Config) { c.MidtransSignatureKey = "" }, "MIDTRANS_SIGNATURE_KEY"},
		"wrong signature key": {func(c *Config) { c.MidtransSignatureKey = c.MidtransServerKey }, "MIDTRANS_SIGNATURE_KEY"},
		"no email key":        {func(c *Config) { c.SendGridAPIKey = "" }, "SENDGRID_API_KEY"},
		"plaintext smtp":      {func(c *Config) { c.EmailProvider, c.SMTPHost, c.SMTPTLS = "smtp", "mail", "none" }, "SMTP_TLS"},
		"unknown email":       {func(c *Config) { c.EmailProvider = "pigeon" }, "EMAIL_PROVIDER"},
		"no support address":  {func(c *Config) { c.SupportEmail = "" }, "SUPPORT_EMAIL"},
		"bad sender":          {func(c *Config) { c.EmailFrom = "nobody" }, "EMAIL_FROM"},
		"no storage":          {func(c *Config) { c.S3Endpoint = "" }, "S3_ENDPOINT"},
		"no storage key":      {func(c *Config) { c.S3SecretKey = "" }, "S3_SECRET_KEY"},
		"local storage key":   {func(c *Config) { c.S3SecretKey = "local-secret-value" }, "S3_SECRET_KEY"},
		"trusts everyone":     {func(c *Config) { c.TrustedProxies = []string{"0.0.0.0/0"} }, "TRUSTED_PROXIES"},
		"unknown environment": {func(c *Config) { c.AppEnv, c.JWTSecret = "prod", "x" }, "JWT_SECRET"},
	} {
		c := production()
		tt.change(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want a complaint about %s", name, err, tt.want)
		}
	}
	staging := production()
	staging.AppEnv, staging.MidtransBaseURL = "staging", "https://api.sandbox.midtrans.com"
	if err := staging.Validate(); err != nil {
		t.Errorf("staging may use the sandbox: %v", err)
	}
}

func TestEveryProblemIsListedWithoutValues(t *testing.T) {
	c := Config{AppEnv: "production", JWTSecret: "topsecretvalue", DatabaseURL: "postgres://u:postgres@h/d", BookingHold: time.Hour}
	err := c.Validate()
	if err == nil {
		t.Fatal("an empty production configuration was accepted")
	}
	for _, want := range []string{"JWT_SECRET", "DATA_ENCRYPTION_KEY", "DATABASE_URL", "REDIS_URL", "FRONTEND_BASE_URL", "ALLOWED_ORIGINS", "MIDTRANS_BASE_URL", "MIDTRANS_SERVER_KEY", "MIDTRANS_SIGNATURE_KEY", "EMAIL_FROM", "EMAIL_PROVIDER"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s is not reported:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "topsecretvalue") {
		t.Error("the error prints a secret")
	}
}
