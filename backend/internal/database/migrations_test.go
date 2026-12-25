package database_test

import (
	"fmt"
	"gorm.io/gorm"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"temu.in/backend/internal/ledger"
	"testing"
	"time"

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
  (2, 'customer@example.test', 'x', 'Customer', 'user', true),
  -- The same mailbox three times; 4 is the only verified one.
  (3, 'Dewi@Example.test', 'x', 'Dewi unverified', 'user', false),
  (4, 'dewi@example.TEST', 'x', 'Dewi', 'provider', true),
  (5, ' dewi@example.test', 'x', 'Dewi spaces', 'user', NULL);
UPDATE users SET verification_token = 'verify-me' WHERE id = 2;
INSERT INTO password_resets (user_id, token_hash, expires_at) VALUES (2, 'reset-me', NOW() + INTERVAL '30 minutes'), (2, 'too-late', NOW() - INTERVAL '1 minute');
INSERT INTO refresh_tokens (token_hash, user_id, expires_at) VALUES ('old', 2, NOW() + INTERVAL '1 day');
INSERT INTO service_providers (id, user_id, business_name, business_type, address) VALUES
  ('00000000-0000-0000-0000-00000000000a', 1, 'Salon', 'salon', 'Jl. Satu');
-- The same name for another owner, a name without any letter, and a second
-- business of one owner.
INSERT INTO service_providers (id, user_id, business_name, business_type, address, created_at) VALUES
  ('00000000-0000-0000-0000-00000000000b', 2, ' SALON! ', 'consultant', 'Jl. Dua', NOW() + INTERVAL '1 day'),
  ('00000000-0000-0000-0000-00000000000c', 4, '???', 'doctor', 'Jl. Tiga', NOW() + INTERVAL '1 day'),
  ('00000000-0000-0000-0000-00000000000d', 4, 'Studio', 'studio', 'Jl. Empat', NOW() + INTERVAL '2 days');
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
  (7, 2, NULL, 'only-intent', NULL, 70000, 'created'),
  (8, 2, 'o8', 'o8', 'tok8', 90000, 'succeeded');
INSERT INTO bookings (id, user_id, provider_id, service_id, customer_name, booking_date, start_time, end_time, status, payment_status, payment_id) VALUES
  (1, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '09:00', '10:00', 'confirmed', 'paid', 1),
  (2, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '10:00', '11:00', 'pending', 'pending', 2),
  (3, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '11:00', '12:00', 'payment_failed', 'failed', 3),
  (4, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '09:30', '10:30', 'cancelled', 'paid', 4),
  (5, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a1', 'C', '2026-08-10', '12:00', '13:00', 'cancelled', 'paid', 5),
  (6, 2, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-0000000000a3', 'C', '2026-08-10', '23:30', '24:00', 'completed', 'not_required', NULL);
INSERT INTO favorites (user_id, service_id) VALUES (2, '00000000-0000-0000-0000-0000000000a1'), (2, '00000000-0000-0000-0000-0000000000a2');
INSERT INTO favorites (user_id, provider_id) VALUES (3, '00000000-0000-0000-0000-00000000000a'), (4, '00000000-0000-0000-0000-00000000000a');
INSERT INTO bookings (id, user_id, provider_id, customer_name, booking_date, start_time, end_time, status, payment_status) VALUES
  (7, 3, '00000000-0000-0000-0000-00000000000a', 'D', '2026-08-11', '09:00', '10:00', 'confirmed', 'not_required'),
  (8, 5, '00000000-0000-0000-0000-00000000000a', 'D', '2026-08-11', '10:00', '11:00', 'confirmed', 'not_required');
INSERT INTO bookings (id, user_id, provider_id, customer_name, booking_date, start_time, end_time, status, payment_status, payment_id) VALUES
  (9, 2, '00000000-0000-0000-0000-00000000000a', 'C', '2026-08-12', '09:00', '10:00', 'pending', 'pending', 8);
INSERT INTO admin_audits (actor_id, action) VALUES (5, 'legacy');
INSERT INTO reviews (booking_id, provider_id, user_id, rating) VALUES (6, '00000000-0000-0000-0000-00000000000a', 2, 5);
SELECT setval('payments_id_seq', 8), setval('bookings_id_seq', 9), setval('users_id_seq', 5);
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

		want(t, db, `SELECT string_agg(COALESCE(booking_id::text, '-'), ',' ORDER BY id) FROM payments`, "1,2,3,4,5,-,-,9")
		want(t, db, `SELECT order_id FROM payments WHERE id = 7`, "only-intent")
		// The cancelled paid booking and the payment without a booking are owed.
		want(t, db, `SELECT string_agg(payment_id || ':' || amount || ':' || status, ',' ORDER BY payment_id) FROM refunds`, "4:150000:manual_required,6:70000:manual_required")
		want(t, db, `SELECT string_agg(payment_status, ',' ORDER BY id) FROM bookings`, "paid,pending,failed,refund_pending,refunded,not_required,not_required,not_required,paid")
		// Paid, but a crash of the old code had left it pending.
		want(t, db, `SELECT status FROM bookings WHERE id = 9`, "confirmed")
		// The old code ignored money that arrived after a denied attempt.
		want(t, db, `SELECT next_check_at IS NOT NULL FROM payments WHERE id = 3`, true)
		want(t, db, `SELECT string_agg(received_amount::text, ',' ORDER BY id) FROM payments`, "150000,0,0,150000,150000,70000,0,90000")

		// Everyone who was visible stays visible, under a readable address.
		want(t, db, `SELECT p.slug || ' ' || p.status || ' ' || c.slug || ' ' || p.rating_count || ' ' || p.rating_avg FROM service_providers p JOIN categories c ON c.id = p.category_id WHERE p.id = '00000000-0000-0000-0000-00000000000a'`, "salon approved kecantikan 1 5.00")
		want(t, db, `SELECT string_agg(slug || ':' || (deleted_at IS NOT NULL), ',' ORDER BY id) FROM service_providers`, "salon:false,salon-000000:false,penyedia:false,studio:false")
		// Every business became one unnamed person who does everything it offers.
		want(t, db, `SELECT string_agg(s.name || ':' || (SELECT COUNT(*) FROM staff_services x WHERE x.staff_id = s.id), ',' ORDER BY s.provider_id) FROM staff s`, ":3,:0,:0,:0")
		want(t, db, `SELECT COUNT(*) FROM bookings b JOIN staff s ON s.id = b.staff_id AND s.provider_id = b.provider_id`, int64(9))
		// A favourite service is now its provider.
		want(t, db, `SELECT COUNT(*) FROM favorites WHERE user_id = 2 AND provider_id = '00000000-0000-0000-0000-00000000000a'`, int64(1))

		// One account per mailbox, owning everything the duplicates had.
		want(t, db, `SELECT string_agg(id || ':' || email || ':' || role, ',' ORDER BY id) FROM users WHERE id > 2`, "4:dewi@example.test:user")
		want(t, db, `SELECT COUNT(*) FROM bookings WHERE user_id = 4`, int64(2))
		want(t, db, `SELECT COUNT(*) FROM favorites WHERE user_id = 4`, int64(1))
		want(t, db, `SELECT actor_id FROM admin_audits`, int64(4))
		if err := db.Exec(`UPDATE users SET email = 'Upper@example.test' WHERE id = 4`).Error; err == nil {
			t.Error("the database accepted an email that is not normalized")
		}

		// The freed slot can be booked again; a held one cannot.
		insert := func(date, start, end string) error {
			return db.Exec(`INSERT INTO bookings (staff_id, user_id, provider_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status)
				VALUES ((SELECT id FROM staff WHERE provider_id = '00000000-0000-0000-0000-00000000000a'), 2, '00000000-0000-0000-0000-00000000000a', ?::date, ?::time, ?::time,
				(?::date + ?::time) AT TIME ZONE 'Asia/Jakarta', (?::date + ?::time) AT TIME ZONE 'Asia/Jakarta', (?::date + ?::time) AT TIME ZONE 'Asia/Jakarta', 'confirmed', 'not_required')`,
				date, start, end, date, start, date, end, date, end).Error
		}
		if err := insert("2026-08-10", "11:00", "12:00"); err != nil {
			t.Errorf("slot of a failed payment is still blocked: %v", err)
		}
		if err := insert("2026-08-10", "09:15", "09:45"); err == nil {
			t.Error("overlap with a confirmed booking was accepted")
		}
		if err := db.Exec(`DELETE FROM bookings WHERE id > 9`).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatal(err)
	}
	upgraded("after up", "expired")
	// Links that were in the mail before the upgrade still work: only the hash
	// of the same token is stored.
	want(t, db, `SELECT string_agg(kind, ',' ORDER BY kind) FROM user_tokens WHERE token_hash IN (encode(digest('verify-me', 'sha256'), 'hex'), encode(digest('reset-me', 'sha256'), 'hex'))`, "email_verification,password_reset")
	want(t, db, `SELECT COUNT(*) FROM user_tokens`, int64(2))

	if err := db.MigrateTo(legacyVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	want(t, db, `SELECT string_agg(price::text, ',' ORDER BY id) FROM services`, "150000.00,100000.00,0.00")
	want(t, db, `SELECT COUNT(*) FROM users`, int64(3))
	want(t, db, `SELECT string_agg(status, ',' ORDER BY id) FROM bookings`, "confirmed,pending,cancelled,cancelled,cancelled,completed,confirmed,confirmed,confirmed")
	want(t, db, `SELECT string_agg(intent_id, ',' ORDER BY id) FROM payments`, "o1,o2,o3,o4,o5,o6,only-intent,o8")
	want(t, db, `SELECT client_secret FROM payments WHERE id = 1`, "tok1")

	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatalf("second up: %v", err)
	}
	// The legacy schema has no "expired", so the down migration made it cancelled.
	upgraded("after down and up", "cancelled")
}

// Decisions made with the new schema must survive a rollback and the next
// upgrade: a suspended business must not come back approved.
func TestRollbackKeepsMarketplaceDecisions(t *testing.T) {
	db := testutil.EmptyDB(t)
	if err := db.MigrateTo(11); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`
		INSERT INTO users (id, email, password, name, role, is_verified) VALUES (1, 'a@example.test', 'x', 'A', 'user', TRUE);
		INSERT INTO service_providers (id, user_id, business_name, address, category_id, slug, city, status, status_reason) VALUES
			('00000000-0000-0000-0000-00000000000a', 1, 'S', 'x', 2, 'nama-lama', 'Bandung', 'suspended', 'keluhan'),
			('00000000-0000-0000-0000-00000000000b', 1, 'T', 'x', 1, 't', 'Bandung', 'approved', '');
		INSERT INTO bookings (id, user_id, provider_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status) VALUES
			(1, 1, '00000000-0000-0000-0000-00000000000b', '2026-01-05', '09:00', '10:00', '2026-01-05 02:00Z', '2026-01-05 03:00Z', '2026-01-05 03:00Z', 'completed', 'not_required'),
			(2, 1, '00000000-0000-0000-0000-00000000000b', '2026-01-05', '10:00', '11:00', '2026-01-05 03:00Z', '2026-01-05 04:00Z', '2026-01-05 04:00Z', 'completed', 'not_required');
		INSERT INTO reviews (booking_id, provider_id, user_id, rating, comment, status, reply) VALUES
			(1, '00000000-0000-0000-0000-00000000000b', 1, 1, 'kasar', 'hidden', ''), (2, '00000000-0000-0000-0000-00000000000b', 1, 4, '', 'published', 'Terima kasih')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateTo(10); err != nil {
		t.Fatal(err)
	}
	// The old code shows active providers and reviews that are not deleted.
	want(t, db, `SELECT string_agg(business_name, ',') FROM service_providers WHERE is_active`, "T")
	want(t, db, `SELECT string_agg(rating::text, ',') FROM reviews WHERE deleted_at IS NULL`, "4")
	if err := db.MigrateTo(11); err != nil {
		t.Fatal(err)
	}
	want(t, db, `SELECT string_agg(slug || ':' || status || ':' || status_reason || ':' || is_active || ':' || rating_count, ',' ORDER BY id) FROM service_providers`,
		"nama-lama:suspended:keluhan:true:0,t:approved::true:1")
	want(t, db, `SELECT string_agg(status || ':' || (deleted_at IS NULL) || ':' || reply, ',' ORDER BY booking_id) FROM reviews`, "hidden:true:,published:true:Terima kasih")
	want(t, db, `SELECT COUNT(*) FROM pg_tables WHERE tablename LIKE 'marketplace_rollback%'`, int64(0))
}

// A business with several people survives a rollback: nobody loses an
// appointment, new ones cannot overlap, and everything returns with the next
// upgrade.
func TestRollbackKeepsStaff(t *testing.T) {
	db := testutil.EmptyDB(t)
	if err := db.MigrateTo(12); err != nil {
		t.Fatal(err)
	}
	const provider = "00000000-0000-0000-0000-00000000000a"
	book := `INSERT INTO bookings (id, user_id, provider_id%s, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status)
		VALUES (%d, 1, '` + provider + `'%s, '2030-01-07', '%s', '%s', '2030-01-07 %[4]s+07', '2030-01-07 %[5]s+07', '2030-01-07 %[5]s+07', '%[6]s', 'not_required')`
	insert := func(id int, person, start, end, status string) error {
		column, value := "", ""
		if person != "" {
			column, value = ", staff_id", ", '00000000-0000-0000-0000-00000000000"+person+"'"
		}
		return db.Exec(fmt.Sprintf(book, column, id, value, start, end, status)).Error
	}
	if err := db.Exec(`
		INSERT INTO users (id, email, password, name, role, is_verified) VALUES (1, 'a@example.test', 'x', 'A', 'user', TRUE);
		INSERT INTO service_providers (id, user_id, business_name, address, category_id, slug, status) VALUES ('` + provider + `', 1, 'S', 'x', 1, 's', 'approved');
		INSERT INTO services (id, provider_id, name, duration, price) VALUES ('00000000-0000-0000-0000-0000000000a1', '` + provider + `', 'Potong', 60, 0), ('00000000-0000-0000-0000-0000000000a2', '` + provider + `', 'Warna', 60, 0);
		INSERT INTO staff (id, provider_id, name, is_active, sort_order) VALUES ('00000000-0000-0000-0000-000000000001', '` + provider + `', 'Ani', TRUE, 0), ('00000000-0000-0000-0000-000000000002', '` + provider + `', 'Budi', TRUE, 1), ('00000000-0000-0000-0000-000000000003', '` + provider + `', 'Cici', FALSE, 2);
		INSERT INTO staff_services (staff_id, service_id, provider_id) VALUES ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000a1', '` + provider + `'), ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-0000000000a2', '` + provider + `');
		INSERT INTO availability_schedules (provider_id, staff_id, day_of_week, start_time, end_time) SELECT provider_id, id, 1, '09:00', '17:00' FROM staff;
		INSERT INTO availability_exceptions (provider_id, staff_id, date, reason) VALUES ('` + provider + `', NULL, '2030-02-01', 'libur'), ('` + provider + `', '00000000-0000-0000-0000-000000000002', '2030-02-02', 'cuti')`).Error; err != nil {
		t.Fatal(err)
	}
	for id, person := range map[int]string{1: "1", 2: "2"} {
		if err := insert(id, person, "09:00", "10:00", "confirmed"); err != nil {
			t.Fatalf("two people at the same time: %v", err)
		}
	}
	if err := insert(3, "1", "09:30", "10:30", "confirmed"); err == nil {
		t.Error("one person was booked twice")
	}

	if err := db.MigrateTo(11); err != nil {
		t.Fatalf("down: %v", err)
	}
	want(t, db, `SELECT COUNT(*) FROM bookings WHERE status = 'confirmed'`, int64(2))
	want(t, db, `SELECT COUNT(*) FROM availability_schedules`, int64(2)) // Cici does not work
	want(t, db, `SELECT string_agg(reason, ',') FROM availability_exceptions`, "libur")
	if err := insert(4, "", "10:00", "11:00", "confirmed"); err != nil {
		t.Errorf("a free time after the rollback: %v", err)
	}
	if err := insert(5, "", "09:30", "09:45", "confirmed"); err == nil {
		t.Error("the old schema accepted an overlap")
	}

	if err := db.MigrateTo(12); err != nil {
		t.Fatalf("up again: %v", err)
	}
	want(t, db, `SELECT string_agg(b.id || ':' || s.name, ',' ORDER BY b.id) FROM bookings b JOIN staff s ON s.id = b.staff_id`, "1:Ani,2:Budi,4:Ani")
	want(t, db, `SELECT string_agg(s.name || ':' || v.name, ',' ORDER BY s.name) FROM staff_services x JOIN staff s ON s.id = x.staff_id JOIN services v ON v.id = x.service_id`, "Ani:Potong,Budi:Warna")
	want(t, db, `SELECT string_agg(s.name, ',' ORDER BY s.name) FROM availability_schedules a JOIN staff s ON s.id = a.staff_id`, "Ani,Budi,Cici")
	want(t, db, `SELECT string_agg(e.reason || ':' || COALESCE(s.name, '-'), ',' ORDER BY e.date) FROM availability_exceptions e LEFT JOIN staff s ON s.id = e.staff_id`, "libur:-,cuti:Budi")
	want(t, db, `SELECT COUNT(*) FROM pg_tables WHERE tablename LIKE 'staff_rollback%'`, int64(0))
	want(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'bookings' AND column_name = 'overlap_exempt'`, int64(0))
}

// What the old code does while this migration is rolled back must not come out
// wrong after the next upgrade.
func TestStaffRollbackWithChangesInBetween(t *testing.T) {
	db := testutil.EmptyDB(t)
	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatal(err)
	}
	run := func(query string) {
		t.Helper()
		if err := db.Exec(query).Error; err != nil {
			t.Fatalf("%.80s: %v", query, err)
		}
	}
	// A: a team of two and somebody who left. B: one person and a colleague on
	// leave. C: will be removed during the rollback.
	run(`
		INSERT INTO users (id, email, password, name, role, is_verified) VALUES (1, 'a@example.test', 'x', 'A', 'user', TRUE);
		INSERT INTO service_providers (id, user_id, business_name, address, category_id, slug, status)
			SELECT ('00000000-0000-0000-0000-00000000000' || x)::uuid, 1, x, 'x', 1, x, 'approved' FROM unnest(ARRAY['a', 'b', 'c']) x;
		INSERT INTO staff (id, provider_id, name, is_active, sort_order) VALUES
			('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000000a', 'Ani', TRUE, 0),
			('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-00000000000a', 'Budi', TRUE, 1),
			('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-00000000000b', 'Eka', TRUE, 0),
			('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-00000000000b', 'Fajar', FALSE, 1),
			('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-00000000000c', 'Gita', TRUE, 0);
		INSERT INTO services (id, provider_id, name, duration, price) VALUES ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-00000000000a', 'Nobody', 60, 0);
		INSERT INTO availability_schedules (provider_id, staff_id, day_of_week, start_time, end_time)
			SELECT provider_id, id, 1, CASE name WHEN 'Budi' THEN TIME '13:00' ELSE TIME '09:00' END, CASE name WHEN 'Budi' THEN TIME '17:00' ELSE TIME '12:00' END FROM staff;
		INSERT INTO availability_exceptions (provider_id, staff_id, date, reason) SELECT provider_id, id, '2030-02-01', name FROM staff WHERE name IN ('Eka', 'Fajar');
		INSERT INTO bookings (id, user_id, provider_id, staff_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status)
			SELECT n, 1, '00000000-0000-0000-0000-00000000000a', ('00000000-0000-0000-0000-0000000000' || who)::uuid, '2030-01-07', '10:00', '11:00', '2030-01-07 03:00Z', '2030-01-07 04:00Z', '2030-01-07 04:00Z', state, 'unpaid'
			FROM (VALUES (1, 'a2', 'expired'), (2, 'a1', 'confirmed'), (3, 'a2', 'confirmed')) x(n, who, state);
		INSERT INTO notifications (type, template, deduplication_key, recipient_email, subject, payload, provider_id) VALUES ('x', 'x', 'k', 'a@example.test', 's', '{"staff_name": "Gita"}', '00000000-0000-0000-0000-00000000000c')`)

	if err := db.MigrateTo(11); err != nil {
		t.Fatal(err)
	}
	// Fajar's leave must not close the business, Eka's does.
	want(t, db, `SELECT string_agg(reason, ',') FROM availability_exceptions`, "Eka")
	run(`UPDATE bookings SET status = 'cancelled' WHERE id = 2`)
	// Money for the expired booking arrives; its time belongs to number 3.
	if err := db.Exec(`UPDATE bookings SET status = 'confirmed' WHERE id = 1`).Error; !database.IsOverlap(err) {
		t.Errorf("a late payment revived a booking on top of another one: %v", err)
	}
	run(`UPDATE bookings SET payment_status = 'refund_pending' WHERE id = 3`) // unrelated changes still work
	run(`DELETE FROM availability_exceptions;
		DELETE FROM availability_schedules;
		INSERT INTO availability_schedules (provider_id, day_of_week, start_time, end_time) VALUES
			('00000000-0000-0000-0000-00000000000a', 1, '09:00', '17:00'), ('00000000-0000-0000-0000-00000000000b', 2, '10:00', '11:00');
		INSERT INTO services (id, provider_id, name, duration, price) VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-00000000000a', 'New', 60, 0);
		UPDATE service_providers SET deleted_at = NOW(), is_active = FALSE WHERE slug = 'c'`)

	if err := db.MigrateTo(latestVersion(t)); err != nil {
		t.Fatal(err)
	}
	want(t, db, `SELECT string_agg(s.name || a.day_of_week || TO_CHAR(a.start_time, ' HH24'), ',' ORDER BY s.name) FROM availability_schedules a JOIN staff s ON s.id = a.staff_id WHERE s.name <> ''`, "Ani1 09,Budi1 13,Eka2 10,Fajar1 09")
	want(t, db, `SELECT string_agg(s.name || ':' || v.name, ',' ORDER BY s.name) FROM staff_services x JOIN staff s ON s.id = x.staff_id JOIN services v ON v.id = x.service_id`, "Ani:New,Budi:New")
	want(t, db, `SELECT string_agg(s.name, ',') FROM availability_exceptions e JOIN staff s ON s.id = e.staff_id`, "Fajar") // the owner deleted Eka's
	want(t, db, `SELECT name || is_active || (deleted_at IS NOT NULL) FROM staff WHERE provider_id = '00000000-0000-0000-0000-00000000000c'`, "falsetrue")
	want(t, db, `SELECT payload::text FROM notifications`, "{}")
	want(t, db, `SELECT COUNT(*) FROM pg_trigger WHERE tgname = 'bookings_respect_exempt'`, int64(0))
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
	pool, err := db.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	if n := pool.Stats().InUse; n != 0 {
		t.Errorf("migrations keep %d connections of the pool", n)
	}
}

// Rolling back and forward must not invent debts: a customer who cancelled
// after the deadline is owed nothing.
func TestRollbackDoesNotInventRefunds(t *testing.T) {
	db := testutil.EmptyDB(t)
	const corrected = 9
	if err := db.MigrateTo(corrected); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`
		INSERT INTO users (id, email, password) VALUES (1, 'a@example.test', 'x');
		INSERT INTO service_providers (id, user_id, business_name, business_type, address) VALUES ('00000000-0000-0000-0000-00000000000a', 1, 'S', 'salon', 'A');
		INSERT INTO bookings (id, user_id, provider_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status, cancelled_by)
			VALUES (1, 1, '00000000-0000-0000-0000-00000000000a', '2026-08-10', '09:00', '10:00', '2026-08-10 02:00Z', '2026-08-10 03:00Z', '2026-08-10 03:00Z', 'cancelled', 'paid', 'customer');
		INSERT INTO payments (id, user_id, booking_id, order_id, amount, received_amount, status) VALUES (1, 1, 1, 'o', 1000, 1000, 'succeeded');
		UPDATE bookings SET payment_id = 1`).Error; err != nil {
		t.Fatal(err)
	}
	for _, v := range []uint{7, corrected} {
		if err := db.MigrateTo(v); err != nil {
			t.Fatal(err)
		}
	}
	want(t, db, `SELECT COUNT(*) FROM refunds`, int64(0))
	want(t, db, `SELECT payment_status FROM bookings`, "paid")
}

// The books start with everything that has happened before they existed, and
// survive a rollback: what was paid out is recorded nowhere else.
func TestLedgerMigration(t *testing.T) {
	db := testutil.EmptyDB(t)
	exec := func(query string) {
		t.Helper()
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	to := func(version uint) {
		t.Helper()
		if err := db.MigrateTo(version); err != nil {
			t.Fatal(err)
		}
	}
	to(21)
	exec(`
		INSERT INTO users (id, email, password) VALUES (1, 'a@example.test', 'x');
		INSERT INTO service_providers (id, user_id, business_name, slug, address, category_id) SELECT '00000000-0000-0000-0000-00000000000a', 1, 'S', 's', 'A', MIN(id) FROM categories;
		INSERT INTO staff (id, provider_id, name) VALUES ('00000000-0000-0000-0000-00000000000b', '00000000-0000-0000-0000-00000000000a', '');
		INSERT INTO promo_codes (id, provider_id, code, kind, value) VALUES (1, NULL, 'TEMU', 'percent', 50), (2, '00000000-0000-0000-0000-00000000000a', 'SENDIRI', 'percent', 50);
		INSERT INTO bookings (id, user_id, provider_id, staff_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status, price, discount, promo_code_id)
			SELECT n, 1, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-00000000000b', '2026-08-10', '09:00', '10:00', t, t + INTERVAL '1 hour', t + INTERVAL '1 hour', 'confirmed', 'paid',
				CASE n WHEN 1 THEN 1000 WHEN 6 THEN 0 ELSE 500 END, CASE WHEN n IN (4, 5) THEN 500 WHEN n = 6 THEN 900 ELSE 0 END, CASE n WHEN 4 THEN 1 WHEN 5 THEN 2 WHEN 6 THEN 1 END
			FROM (SELECT n, TIMESTAMPTZ '2026-08-10 02:00Z' + n * INTERVAL '1 day' AS t FROM generate_series(1, 6) n) x;
		INSERT INTO payments (id, user_id, booking_id, order_id, amount, received_amount, status) VALUES
			(1, 1, 1, 'a', 1000, 1000, 'succeeded'), (2, 1, 1, 'b', 1000, 1000, 'refunded'), (3, 1, 2, 'c', 500, 500, 'succeeded'), (4, 1, 3, 'd', 700, 0, 'expired'),
			(5, 1, 4, 'e', 500, 500, 'succeeded'), (6, 1, 5, 'f', 500, 500, 'succeeded');
		INSERT INTO refunds (payment_id, booking_id, refund_key, amount, reason, status, next_attempt_at, completed_at) VALUES
			(2, 1, 'r1', 1000, 'duplicate_payment', 'succeeded', NOW(), NOW()), (3, 2, 'r2', 500, 'customer_cancelled', 'dismissed', NOW(), NOW())`)
	to(22)
	const books = `SELECT STRING_AGG(CONCAT_WS(' ', booking_id, kind, amount), ', ' ORDER BY booking_id, id) FROM ledger_entries`
	start := "1 payment 2000, 1 refund -1000, 2 payment 500, 4 payment 500, 4 subsidy 500, 5 payment 500, 6 subsidy 900"
	want(t, db, books, start)
	want(t, db, `SELECT COUNT(*) FROM bookings WHERE platform_fee_bps = 0`, int64(5))

	exec(`
		INSERT INTO payout_accounts VALUES ('00000000-0000-0000-0000-00000000000a', 'BCA', 'S', 'x', '7890', NOW());
		INSERT INTO payouts (provider_id, amount, status, bank_name, account_holder, last4, closed_at) VALUES ('00000000-0000-0000-0000-00000000000a', 3000, 'paid', 'BCA', 'S', '7890', NOW());
		INSERT INTO ledger_entries (provider_id, payout_id, kind, amount) VALUES ('00000000-0000-0000-0000-00000000000a', 1, 'payout', -3000);
		UPDATE bookings SET platform_fee_bps = 1000 WHERE id = 2;
		INSERT INTO ledger_entries (provider_id, booking_id, kind, amount) VALUES ('00000000-0000-0000-0000-00000000000a', 2, 'fee', -50)`)
	to(21)
	// The older version goes on working, and a customer gets their money back.
	exec(`INSERT INTO refunds (payment_id, booking_id, refund_key, amount, reason, status, next_attempt_at) VALUES (5, 4, 'r3', 500, 'customer_cancelled', 'pending', NOW())`)
	to(22)
	want(t, db, books, "1 payment 2000, 1 refund -1000, 2 payment 500, 2 fee -50, 4 payment 500, 4 subsidy 500, 4 subsidy -500, 4 refund -500, 5 payment 500, 6 subsidy 900, payout -3000")
	want(t, db, `SELECT platform_fee_bps FROM bookings WHERE id = 2`, int64(1000))
	want(t, db, `SELECT COUNT(*) FROM payout_accounts`, int64(1))
	exec(`INSERT INTO payouts (provider_id, amount, bank_name, account_holder, last4) VALUES ('00000000-0000-0000-0000-00000000000a', 1, 'BCA', 'S', '7890')`) // the numbers go on
	to(21)
	to(22)
	want(t, db, `SELECT SUM(amount) FROM ledger_entries`, int64(-150)) // as before
}

// The SQL of the migration and ledger.Sync have to agree to the rupiah, also
// after a rollback during which money was returned.
func TestLedgerMigrationAgreesWithTheCode(t *testing.T) {
	for _, tc := range []struct {
		name          string
		fee, discount int
		refund        int
		between       bool // the refund happens while the older version runs
	}{
		{"a third is returned", 0, 1000, 1000, false},
		{"two thirds are returned", 0, 1000, 2000, false},
		{"everything is returned during a rollback", 1000, 0, 3000, true},
		{"a part is returned during a rollback, with a discount and a fee", 1000, 1000, 1000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.EmptyDB(t)
			exec := func(query string) {
				t.Helper()
				if err := db.Exec(query).Error; err != nil {
					t.Fatal(err)
				}
			}
			to := func(version uint) {
				t.Helper()
				if err := db.MigrateTo(version); err != nil {
					t.Fatal(err)
				}
			}
			sync := func() {
				t.Helper()
				if err := db.Transaction(func(tx *gorm.DB) error { return (&ledger.Ledger{FeeBPS: tc.fee}).Sync(tx, 1, time.Now()) }); err != nil {
					t.Fatal(err)
				}
			}
			books := func() (out string) {
				db.Raw(`SELECT STRING_AGG(kind || ' ' || sum, ', ' ORDER BY kind) FROM (SELECT kind, SUM(amount) AS sum FROM ledger_entries GROUP BY kind) x WHERE sum <> 0`).Scan(&out)
				return out
			}
			refund := fmt.Sprintf(`INSERT INTO refunds (payment_id, booking_id, refund_key, amount, reason, status, next_attempt_at, completed_at) VALUES (1, 1, 'r1', %d, 'external', 'succeeded', NOW(), NOW())`, tc.refund)
			to(21)
			exec(fmt.Sprintf(`
				INSERT INTO users (id, email, password) VALUES (1, 'a@example.test', 'x');
				INSERT INTO service_providers (id, user_id, business_name, slug, address, category_id) SELECT '00000000-0000-0000-0000-00000000000a', 1, 'S', 's', 'A', MIN(id) FROM categories;
				INSERT INTO staff (id, provider_id, name) VALUES ('00000000-0000-0000-0000-00000000000b', '00000000-0000-0000-0000-00000000000a', '');
				INSERT INTO promo_codes (id, provider_id, code, kind, value) VALUES (1, NULL, 'TEMU', 'percent', 50);
				INSERT INTO bookings (id, user_id, provider_id, staff_id, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status, price, discount, promo_code_id)
					VALUES (1, 1, '00000000-0000-0000-0000-00000000000a', '00000000-0000-0000-0000-00000000000b', '2026-08-10', '09:00', '10:00', '2026-08-10 02:00Z', '2026-08-10 03:00Z', '2026-08-10 03:00Z', 'confirmed', 'paid', 3000, %d, 1);
				INSERT INTO payments (id, user_id, booking_id, order_id, amount, received_amount, status) VALUES (1, 1, 1, 'a', 3000, 3000, 'succeeded')`, tc.discount))
			if tc.between {
				to(22)
				exec("ALTER TABLE ledger_entries DISABLE TRIGGER ALL; DELETE FROM ledger_entries; ALTER TABLE ledger_entries ENABLE TRIGGER ALL; UPDATE bookings SET platform_fee_bps = NULL")
				sync() // as the application wrote it, with a fee
				to(21)
			}
			exec(refund)
			to(22)
			migrated := books()
			sync()
			if synced := books(); migrated != synced {
				t.Errorf("the migration writes %q, the code %q", migrated, synced)
			}
			to(21)
			to(22)
			if again := books(); again != migrated {
				t.Errorf("down and up again: %q, want %q", again, migrated)
			}
		})
	}
}

// A rollback leaves the schema of the newer version. Its migrate command has
// nothing to do there, and must not fail: every deployment runs it.
func TestMigrateOnANewerSchema(t *testing.T) {
	db := testutil.EmptyDB(t)
	if err := db.RunMigrations(); err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE schema_migrations SET version = version + 1")
	if err := db.RunMigrations(); err != nil {
		t.Errorf("newer schema: %v", err)
	}
	db.Exec("UPDATE schema_migrations SET dirty = TRUE")
	if err := db.RunMigrations(); err == nil {
		t.Error("a migration that failed halfway was ignored")
	}
}
