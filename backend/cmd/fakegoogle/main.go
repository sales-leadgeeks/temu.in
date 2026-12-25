// Command fakegoogle runs the development stand-in for Google's sign-in. It is
// built only into the dev-tools image, never into the production one.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"temu.in/backend/internal/fakegoogle"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := env("FAKE_GOOGLE_ADDR", ":8091")
	server := &http.Server{
		Addr: addr,
		Handler: fakegoogle.New(fakegoogle.Config{
			ClientID:     env("GOOGLE_CLIENT_ID", "fake-client"),
			ClientSecret: env("GOOGLE_CLIENT_SECRET", "fake-client-key"),
			RedirectURL:  env("FRONTEND_BASE_URL", "http://localhost:5173") + "/api/auth/google/callback",
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	slog.Info("fake Google listening", "addr", addr)
	if err := server.ListenAndServe(); err != nil {
		slog.Error("fake Google stopped", "error", err)
		os.Exit(1)
	}
}
