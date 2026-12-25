package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	gormPG "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const maxOpenConns = 20

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrations exposes the embedded migration files.
func Migrations() fs.FS { return migrationsFS }

type DB struct {
	*gorm.DB
	sqlDB *sql.DB
}

func Connect(databaseURL string) (*DB, error) {
	gormDB, err := gorm.Open(gormPG.Open(databaseURL), &gorm.Config{
		// Queries are logged without their parameters: those carry emails,
		// names and token hashes.
		Logger: slowOnly{logger.NewSlogLogger(slog.Default(), logger.Config{
			SlowThreshold:             500 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
		})},
	})
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}

	// PostgreSQL allows 100 connections by default; every replica gets a bounded
	// share, and requests queue for one instead of failing.
	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(maxOpenConns / 2)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	return &DB{DB: gormDB, sqlDB: sqlDB}, nil
}

// migrate runs f on a connection of its own and returns it to the pool.
func (db *DB) migrate(f func(*migrate.Migrate) error) (err error) {
	ctx := context.Background()
	conn, err := db.sqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("get a connection: %w", err)
	}
	driver, err := postgres.WithConnection(ctx, conn, &postgres.Config{})
	if err != nil {
		return errors.Join(fmt.Errorf("create postgres driver: %w", err), conn.Close())
	}
	source, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return errors.Join(fmt.Errorf("create migration source: %w", err), conn.Close())
	}
	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return errors.Join(fmt.Errorf("create migrator: %w", err), conn.Close())
	}
	defer func() {
		sourceErr, connErr := m.Close() // closes the connection, not the pool
		err = errors.Join(err, sourceErr, connErr)
	}()
	if err := f(m); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

// RunMigrations brings the schema to the latest version.
func (db *DB) RunMigrations() error {
	latest, err := latestMigration()
	if err != nil {
		return err
	}
	if err := db.migrate(func(m *migrate.Migrate) error {
		// After a rollback of the application the schema is newer than this version
		// knows, and stays so.
		if version, dirty, err := m.Version(); err == nil && !dirty && version > latest {
			slog.Warn("the database is newer than this version; nothing to migrate", "schema", version, "expected", latest)
			return nil
		}
		return m.Up()
	}); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}

// MigrateTo moves the schema up or down to version.
func (db *DB) MigrateTo(version uint) error {
	if err := db.migrate(func(m *migrate.Migrate) error { return m.Migrate(version) }); err != nil {
		return fmt.Errorf("migrate to version %d: %w", version, err)
	}
	return nil
}

// CheckSchema refuses to start on a database that lacks migrations this version
// needs. A newer schema is fine: that is what a rollback of the API meets.
func (db *DB) CheckSchema() error {
	wanted, err := latestMigration()
	if err != nil {
		return err
	}
	return db.migrate(func(m *migrate.Migrate) error {
		version, dirty, err := m.Version()
		switch {
		case errors.Is(err, migrate.ErrNilVersion):
			return errors.New("the database is empty; run the migrate command first")
		case err != nil:
			return fmt.Errorf("read schema version: %w", err)
		case dirty:
			return fmt.Errorf("migration %d failed halfway; repair it before starting the API", version)
		case version < wanted:
			return fmt.Errorf("the database is at migration %d and this version needs %d; run the migrate command first", version, wanted)
		case version > wanted:
			slog.Warn("the database is newer than this version of the API", "schema", version, "expected", wanted)
		}
		return nil
	})
}

// latestMigration is the highest number among the embedded files.
func latestMigration() (uint, error) {
	files, err := fs.Glob(migrationsFS, "migrations/*.up.sql")
	if err != nil {
		return 0, err
	}
	var latest uint64
	for _, name := range files {
		number, _, _ := strings.Cut(strings.TrimPrefix(name, "migrations/"), "_")
		n, err := strconv.ParseUint(number, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("migration %s has no number", name)
		}
		latest = max(latest, n)
	}
	return uint(latest), nil
}

func (db *DB) Close() error {
	return db.sqlDB.Close()
}

// Pinger returns a readiness check that pings the database's connection pool.
func Pinger(db *gorm.DB) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if db == nil {
			return errors.New("database is not configured")
		}
		sqlDB, err := db.DB()
		if err != nil {
			return fmt.Errorf("get sql.DB: %w", err)
		}
		return sqlDB.PingContext(ctx)
	}
}

// slowOnly logs slow queries. A failed one is returned, and whoever asked knows
// whether it matters: a time that was taken a moment earlier is no error.
type slowOnly struct{ logger.Interface }

func (l slowOnly) LogMode(level logger.LogLevel) logger.Interface {
	return slowOnly{l.Interface.LogMode(level)}
}

func (l slowOnly) Trace(ctx context.Context, begin time.Time, query func() (string, int64), _ error) {
	l.Interface.Trace(ctx, begin, query, nil)
}
