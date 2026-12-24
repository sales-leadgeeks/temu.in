// Command fakemidtrans runs the development stand-in for Midtrans. It is built
// only into the dev-tools image, never into the production one.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"temu.in/backend/internal/fakemidtrans"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := env("FAKE_MIDTRANS_ADDR", ":8090")
	server := &http.Server{
		Addr: addr,
		Handler: fakemidtrans.New(fakemidtrans.Config{
			ServerKey:    env("MIDTRANS_SERVER_KEY", "fake-server-key"),
			SignatureKey: env("MIDTRANS_SIGNATURE_KEY", "fake-signature-key"),
			PublicURL:    env("FAKE_MIDTRANS_PUBLIC_URL", "http://localhost:8090"),
			WebhookURL:   env("FAKE_MIDTRANS_WEBHOOK_URL", "http://localhost:8080/api/payments/webhook"),
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	slog.Info("fake Midtrans listening", "addr", addr)
	if err := server.ListenAndServe(); err != nil {
		slog.Error("fake Midtrans stopped", "error", err)
		os.Exit(1)
	}
}
