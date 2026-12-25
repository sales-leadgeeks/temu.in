// Command fakes runs the development stand-ins for Midtrans, Google and
// WhatsApp, each on a port of its own. It is built only into the dev-tools image,
// never into the production one.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"temu.in/backend/internal/fakegoogle"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/fakewhatsapp"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	stopped := make(chan error)
	serve := func(name, addr string, handler http.Handler) {
		server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
		slog.Info("listening", "fake", name, "addr", addr)
		go func() { stopped <- server.ListenAndServe() }()
	}
	serve("midtrans", ":8090", fakemidtrans.New(fakemidtrans.Config{
		ServerKey:    env("MIDTRANS_SERVER_KEY", "fake-server-key"),
		SignatureKey: env("MIDTRANS_SIGNATURE_KEY", "fake-signature-key"),
		PublicURL:    env("FAKE_MIDTRANS_PUBLIC_URL", "http://localhost:8090"),
		WebhookURL:   env("FAKE_MIDTRANS_WEBHOOK_URL", "http://localhost:8080/api/payments/webhook"),
	}))
	serve("google", ":8091", fakegoogle.New(fakegoogle.Config{
		ClientID:     env("GOOGLE_CLIENT_ID", "fake-client"),
		ClientSecret: env("GOOGLE_CLIENT_SECRET", "fake-client-key"),
		RedirectURL:  env("FRONTEND_BASE_URL", "http://localhost:5173") + "/api/auth/google/callback",
	}))
	serve("whatsapp", ":8092", fakewhatsapp.New(env("WHATSAPP_ACCESS_TOKEN", "fake-token"), env("WHATSAPP_PHONE_NUMBER_ID", "100000000000001")))
	slog.Error("a fake stopped", "error", <-stopped)
	os.Exit(1)
}
