// Command backup makes encrypted copies of the database.
//
//	backup keygen              make a key pair; keep the private half off the server
//	backup run                 make a copy every day (the container's command)
//	backup once                make a copy now
//	backup list                show the copies
//	backup restore NAME DB     write a copy into the empty database DB on the same
//	                           server; the private key is read from standard input
//
// Settings: DATABASE_URL, BACKUP_RECIPIENT (the public key), BACKUP_DIR,
// BACKUP_RETENTION_DAYS, BACKUP_AT ("19:30", UTC), METRICS_ADDR, and for a second
// place away from the server BACKUP_S3_ENDPOINT, _REGION, _BUCKET, _FOLDER,
// _ACCESS_KEY and _SECRET_KEY.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"temu.in/backend/internal/backup"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := command(ctx, os.Args[1:]); err != nil {
		slog.Error("backup", "error", err)
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: backup keygen | run | once | list | restore NAME DATABASE")
	}
	if args[0] == "keygen" {
		return keygen()
	}
	stores, err := stores()
	if err != nil {
		return err
	}
	switch {
	case args[0] == "run" && len(args) == 1:
		return run(ctx, stores)
	case args[0] == "once" && len(args) == 1:
		cfg, err := config(stores)
		if err != nil {
			return err
		}
		return once(ctx, cfg)
	case args[0] == "list" && len(args) == 1:
		for _, store := range stores {
			names, err := backup.Copies(ctx, store)
			if err != nil {
				return fmt.Errorf("list %s: %w", store.Name(), err)
			}
			fmt.Printf("%s: %d\n", store.Name(), len(names))
			for _, name := range names {
				fmt.Println("  " + name)
			}
		}
		return nil
	case args[0] == "restore" && len(args) == 3:
		return restore(ctx, stores, args[1], args[2])
	}
	return fmt.Errorf("unknown command %q", args)
}

func keygen() error {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		return err
	}
	fmt.Println("# Public key, for BACKUP_RECIPIENT on the server:")
	fmt.Println(identity.Recipient())
	fmt.Println("# Private key. Without it no backup can be read. Store it in a password")
	fmt.Println("# manager and on paper, never on the server:")
	fmt.Println(identity)
	return nil
}

func stores() ([]backup.Store, error) {
	out := []backup.Store{backup.Directory(env("BACKUP_DIR", "/backups"))}
	if os.Getenv("BACKUP_S3_BUCKET") == "" {
		return out, nil
	}
	bucket, err := backup.NewBucket(backup.BucketConfig{Endpoint: os.Getenv("BACKUP_S3_ENDPOINT"), Region: env("BACKUP_S3_REGION", "us-east-1"), Name: os.Getenv("BACKUP_S3_BUCKET"),
		Folder: env("BACKUP_S3_FOLDER", "temu-in"), AccessKey: os.Getenv("BACKUP_S3_ACCESS_KEY"), SecretKey: os.Getenv("BACKUP_S3_SECRET_KEY")})
	if err != nil {
		return nil, err
	}
	return append(out, bucket), nil
}

func config(stores []backup.Store) (backup.Config, error) {
	recipient, err := age.ParseX25519Recipient(os.Getenv("BACKUP_RECIPIENT"))
	if err != nil {
		return backup.Config{}, fmt.Errorf("BACKUP_RECIPIENT is not a public key (see backup keygen): %w", err)
	}
	days, err := strconv.Atoi(env("BACKUP_RETENTION_DAYS", "30"))
	if err != nil || days < 1 {
		return backup.Config{}, errors.New("BACKUP_RETENTION_DAYS must be a number of days")
	}
	if os.Getenv("DATABASE_URL") == "" {
		return backup.Config{}, errors.New("DATABASE_URL is missing")
	}
	return backup.Config{DatabaseURL: os.Getenv("DATABASE_URL"), Recipient: recipient, Dir: env("BACKUP_DIR", "/backups"), Stores: stores,
		Retention: time.Duration(days) * 24 * time.Hour, Now: time.Now}, nil
}

func once(ctx context.Context, cfg backup.Config) error {
	started := time.Now()
	result, err := backup.Run(ctx, cfg)
	if result != nil {
		slog.InfoContext(ctx, "backup made", "name", result.Name, "bytes", result.Size, "took", time.Since(started).Round(time.Millisecond).String())
	}
	return err
}

func run(ctx context.Context, stores []backup.Store) error {
	cfg, err := config(stores)
	if err != nil {
		return err
	}
	clock, err := time.Parse("15:04", env("BACKUP_AT", "19:30")) // half past two at night in Jakarta
	if err != nil {
		return errors.New(`BACKUP_AT must look like "19:30"`)
	}
	at := time.Duration(clock.Hour())*time.Hour + time.Duration(clock.Minute())*time.Minute

	registry := prometheus.NewRegistry()
	last := prometheus.NewGauge(prometheus.GaugeOpts{Name: "temu_backup_last_success_timestamp_seconds", Help: "When the latest complete backup was made."})
	size := prometheus.NewGauge(prometheus.GaugeOpts{Name: "temu_backup_size_bytes", Help: "Size of the latest backup."})
	registry.MustRegister(last, size)
	if addr := os.Getenv("METRICS_ADDR"); addr != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
		server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() { slog.Error("metrics are not available", "error", server.ListenAndServe()) }()
	}

	// The last place counts: a copy that is only on this server is not safe.
	latest, err := backup.Latest(ctx, stores[len(stores)-1])
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.WarnContext(ctx, "looking for earlier backups failed", "error", err)
	}
	if !latest.IsZero() {
		last.Set(float64(latest.Unix()))
	}
	backup.Schedule(ctx, at, latest, time.Now, func(ctx context.Context) {
		started := time.Now()
		result, err := backup.Run(ctx, cfg)
		if result != nil {
			size.Set(float64(result.Size))
		}
		if err != nil {
			slog.ErrorContext(ctx, "backup failed", "error", err)
			return
		}
		last.SetToCurrentTime()
		slog.InfoContext(ctx, "backup made", "name", result.Name, "bytes", result.Size, "took", time.Since(started).Round(time.Millisecond).String())
	})
	return nil
}

func restore(ctx context.Context, stores []backup.Store, name, database string) error {
	target, err := url.Parse(os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("DATABASE_URL is not an address") // the error would show the password
	}
	target.Path = "/" + database
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
	if err != nil {
		return err
	}
	identity, err := findIdentity(string(raw))
	if err != nil {
		return err
	}
	var errs error
	for _, store := range stores {
		file, err := store.Open(ctx, name)
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("open in %s: %w", store.Name(), err))
			continue
		}
		defer file.Close()
		if err := backup.Restore(ctx, file, identity, target.String()); err != nil {
			return err
		}
		slog.InfoContext(ctx, "restored", "name", name, "from", store.Name())
		return nil
	}
	return errs
}

// findIdentity takes the private key out of what keygen printed.
func findIdentity(text string) (age.Identity, error) {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			return age.ParseX25519Identity(line)
		}
	}
	return nil, errors.New("no private key on standard input")
}
