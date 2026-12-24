package database_test

import (
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"

	"temu.in/backend/internal/database"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

// legacyVersion is the schema that was in production use before this series of
// migrations. legacyRows is data in every shape that schema allowed.
const legacyVersion = 5

const legacyRows = `
INSERT INTO users (id, email, password, name, role, is_verified) VALUES
  (1, 'owner@example.test', 'x', 'Owner', 'user', true),
  (2, 'customer@example.test', 'x', 'Customer', 'user', true);
INSERT INTO service_providers (id, user_id, business_name, business_type, address) VALUES
  ('00000000-0000-0000-0000-00000000000a', 1, 'Salon', 'salon', 'Jl. Satu');
INSERT INTO services (id, provider_id, name, duration, price) VALUES
  ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000000a', 'Whole', 60, 150000.00),
  ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-00000000000a', 'Fraction', 30, 99999.50),
  ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-00000000000a', 'Free', 30, 0);
`

func latestVersion(t *testing.T) uint {
	t.Helper()
	entries, err := fs.ReadDir(database.Migrations(), "migrations")
	if err != nil {
		t.Fatal(err)
	}
	latest := 0
	for _, e := range entries {
		n, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0])
		if err != nil {
			t.Fatalf("migration %q has no number: %v", e.Name(), err)
		}
		latest = max(latest, n)
	}
	return uint(latest)
}

func scalar[T any](t *testing.T, db *database.DB, query string) T {
	t.Helper()
	var out T
	if err := db.Raw(query).Scan(&out).Error; err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return out
}

func want[T comparable](t *testing.T, db *database.DB, query string, expected T) {
	t.Helper()
	if got := scalar[T](t, db, query); got != expected {
		t.Errorf("%s = %v, want %v", query, got, expected)
	}
}

// TestMigrationsRoundTripWithData applies every later migration to a legacy
// database with rows, reverts them and applies them again.
func TestMigrationsRoundTripWithData(t *testing.T) {
	db := testutil.EmptyDB(t)
	if err := db.MigrateTo(legacyVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(legacyRows).Error; err != nil {
		t.Fatalf("insert legacy rows: %v", err)
	}
	upgraded := func(stage string) {
		t.Helper()
		t.Log(stage)
		want(t, db, `SELECT string_agg(price::text, ',' ORDER BY id) FROM services`, "150000,100000,0")
		want(t, db, `SELECT data_type FROM information_schema.columns WHERE table_name = 'services' AND column_name = 'price'`, "bigint")
	}
	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatal(err)
	}
	upgraded("after up")

	if err := db.MigrateTo(legacyVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	want(t, db, `SELECT string_agg(price::text, ',' ORDER BY id) FROM services`, "150000.00,100000.00,0.00")
	want(t, db, `SELECT COUNT(*) FROM users`, int64(2))

	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatalf("second up: %v", err)
	}
	upgraded("after down and up")
}

// TestMigrationsRevertCompletely runs every down migration to an empty schema.
func TestMigrationsRevertCompletely(t *testing.T) {
	db := testutil.EmptyDB(t)
	latest := latestVersion(t)
	if err := db.RunMigrations(); err != nil {
		t.Fatal(err)
	}
	for v := latest - 1; v >= 1; v-- {
		if err := db.MigrateTo(v); err != nil {
			t.Fatalf("down to %d: %v", v, err)
		}
	}
	if err := db.RunMigrations(); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
