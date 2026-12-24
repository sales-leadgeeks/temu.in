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
INSERT INTO payments (id, user_id, order_id, intent_id, client_secret, amount, status) VALUES
  (1, 2, 'o1', 'o1', 'tok1', 150000, 'succeeded'),
  (2, 2, 'o2', 'o2', 'tok2', 150000, 'pending'),
  (3, 2, 'o3', 'o3', 'tok3', 150000, 'failed'),
  (4, 2, 'o4', 'o4', 'tok4', 150000, 'succeeded'),
  (5, 2, 'o5', 'o5', 'tok5', 150000, 'refunded'),
  (6, 2, 'o6', 'o6', 'tok6', 70000, 'succeeded'),
  (7, 2, NULL, 'only-intent', NULL, 70000, 'created');
INSERT INTO bookings (id, user_id, provider_id, service_id, customer_name, booking_date, start_time, end_time, status, payment_status, payment_id) VALUES
  (1, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '09:00', '10:00', 'confirmed', 'paid', 1),
  (2, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '10:00', '11:00', 'pending', 'pending', 2),
  (3, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '11:00', '12:00', 'payment_failed', 'failed', 3),
  (4, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '09:30', '10:30', 'cancelled', 'paid', 4),
  (5, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '12:00', '13:00', 'cancelled', 'paid', 5),
  (6, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a3', 'C', '2026-08-10', '23:30', '24:00', 'completed', 'not_required', NULL);
INSERT INTO reviews (booking_id, provider_id, user_id, rating) VALUES (6, '00000000-0000-0000-0000-00000000000a', 2, 5);
SELECT setval('payments_id_seq', 7), setval('bookings_id_seq', 6), setval('users_id_seq', 2);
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
	upgraded := func(stage, lapsedStatus string) {
		t.Helper()
		t.Log(stage)
		want(t, db, `SELECT string_agg(price::text, ',' ORDER BY id) FROM services`, "150000,100000,0")
		want(t, db, `SELECT data_type FROM information_schema.columns WHERE table_name = 'services' AND column_name = 'price'`, "bigint")

		// Wall clock -> instant in the provider's zone (WIB), including 24:00.
		want(t, db, `SELECT (starts_at = '2026-08-10 02:00:00Z' AND ends_at = '2026-08-10 03:00:00Z') FROM bookings WHERE id = 1`, true)
		want(t, db, `SELECT ends_at = '2026-08-10 17:00:00Z' FROM bookings WHERE id = 6`, true)
		want(t, db, `SELECT COUNT(*) FROM bookings WHERE status = 'pending' AND expires_at > NOW()`, int64(1))
		want(t, db, `SELECT status FROM bookings WHERE id = 3`, lapsedStatus)
		want(t, db, `SELECT service_name || ' ' || price FROM bookings WHERE id = 1`, "Whole 150000")

		want(t, db, `SELECT string_agg(COALESCE(booking_id::text, '-'), ',' ORDER BY id) FROM payments`, "1,2,3,4,5,-,-")
		want(t, db, `SELECT order_id FROM payments WHERE id = 7`, "only-intent")
		// The cancelled paid booking and the payment without a booking are owed.
		want(t, db, `SELECT string_agg(payment_id || ':' || amount || ':' || status, ',' ORDER BY payment_id) FROM refunds`, "4:150000:manual_required,6:70000:manual_required")
		want(t, db, `SELECT string_agg(payment_status, ',' ORDER BY id) FROM bookings`, "paid,pending,failed,refund_pending,refunded,not_required")

		// The freed slot can be booked again; a held one cannot.
		insert := func(date, start, end string) error {
			return db.Exec(`INSERT INTO bookings (user_id, provider_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status)
				VALUES (2, '00000000-0000-0000-0000-00000000000a', ?::date, ?::time, ?::time,
				(?::date + ?::time) AT TIME ZONE 'Asia/Jakarta', (?::date + ?::time) AT TIME ZONE 'Asia/Jakarta', (?::date + ?::time) AT TIME ZONE 'Asia/Jakarta', 'confirmed', 'not_required')`,
				date, start, end, date, start, date, end, date, end).Error
		}
		if err := insert("2026-08-10", "11:00", "12:00"); err != nil {
			t.Errorf("slot of a failed payment is still blocked: %v", err)
		}
		if err := insert("2026-08-10", "09:15", "09:45"); err == nil {
			t.Error("overlap with a confirmed booking was accepted")
		}
		if err := db.Exec(`DELETE FROM bookings WHERE id > 6`).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatal(err)
	}
	upgraded("after up", "expired")

	if err := db.MigrateTo(legacyVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	want(t, db, `SELECT string_agg(price::text, ',' ORDER BY id) FROM services`, "150000.00,100000.00,0.00")
	want(t, db, `SELECT COUNT(*) FROM users`, int64(2))
	want(t, db, `SELECT string_agg(status, ',' ORDER BY id) FROM bookings`, "confirmed,pending,cancelled,cancelled,cancelled,completed")
	want(t, db, `SELECT string_agg(intent_id, ',' ORDER BY id) FROM payments`, "o1,o2,o3,o4,o5,o6,only-intent")
	want(t, db, `SELECT client_secret FROM payments WHERE id = 1`, "tok1")

	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatalf("second up: %v", err)
	}
	// The legacy schema has no "expired", so the down migration made it cancelled.
	upgraded("after down and up", "cancelled")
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
