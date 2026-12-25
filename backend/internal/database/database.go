package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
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
		Logger: logger.NewSlogLogger(slog.Default(), logger.Config{
			SlowThreshold:             500 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
		}),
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
	if err := db.migrate((*migrate.Migrate).Up); err != nil {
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
