// Command seed migrates the database and loads development data. It refuses to
// run outside a development environment and is not part of the production image.
package main

import (
	"log/slog"
	"os"
	"time"

	"github.com/joho/godotenv"

	"temu.in/backend/internal/database"
	"temu.in/backend/internal/seeder"
)

func main() {
	_ = godotenv.Load()
	if err := run(os.Getenv("APP_ENV"), os.Getenv("DATABASE_URL")); err != nil {
		slog.Error("seed failed", "error", err)
		os.Exit(1)
	}
	slog.Info("development data is ready", "accounts", "admin@temu.test, budi@temu.test, sari@temu.test, andi@temu.test, rina@temu.test", "password", seeder.DevPassword)
}

func run(appEnv, databaseURL string) error {
	db, err := database.Connect(databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.RunMigrations(); err != nil {
		return err
	}
	return seeder.SeedDevelopment(db.DB, appEnv, time.Now())
}
