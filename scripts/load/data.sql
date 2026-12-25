-- About 100,000 bookings of 500 businesses and 20,000 customers in an empty,
-- migrated database. One business is far busier than the others, because that is
-- where slow queries hide. Accounts: owner1@, customer1@ … @load.test and
-- admin@load.test, all with the password hash passed as :hash.
\set ON_ERROR_STOP on
BEGIN;
-- Triggers and foreign keys rest: the rows below fit together.
SET session_replication_role = replica;
SELECT setseed(0.42);

INSERT INTO users (id, email, password, name, role, is_verified, created_at)
SELECT n, CASE WHEN n = 1 THEN 'admin@load.test' WHEN n <= 501 THEN 'owner' || n - 1 || '@load.test' ELSE 'customer' || n - 501 || '@load.test' END,
    :'hash', (ARRAY['Budi', 'Dewi', 'Sari', 'Andi', 'Rina', 'Agus', 'Putri', 'Joko'])[1 + n % 8] || ' ' || n, CASE WHEN n = 1 THEN 'admin' ELSE 'user' END, TRUE, NOW() - (n % 400) * INTERVAL '1 day'
FROM generate_series(1, 20501) n;

INSERT INTO service_providers (id, user_id, business_name, slug, description, address, city, phone, category_id, status, reviewed_at, created_at)
SELECT ('00000000-0000-4000-8000-' || LPAD(n::text, 12, '0'))::uuid, n + 1,
    (ARRAY['Salon', 'Klinik', 'Studio', 'Bengkel', 'Barbershop', 'Kursus'])[1 + n % 6] || ' ' || (ARRAY['Melati', 'Kenanga', 'Cendana', 'Merpati', 'Garuda', 'Pelangi', 'Sejahtera'])[1 + n % 7] || ' ' || n,
    'usaha-' || n, 'Melayani dengan janji temu sejak lama. Nomor ' || n, 'Jl. Contoh No. ' || n,
    (ARRAY['Jakarta Selatan', 'Bandung', 'Surabaya', 'Semarang', 'Medan', 'Denpasar', 'Makassar', 'Yogyakarta'])[1 + n % 8], '0215550' || LPAD(n::text, 3, '0'),
    (SELECT id FROM categories ORDER BY id LIMIT 1 OFFSET n % 9), 'approved', NOW(), NOW() - INTERVAL '400 days'
FROM generate_series(1, 500) n;

INSERT INTO services (id, provider_id, name, duration, price, sort_order)
SELECT ('00000000-0000-4000-9000-' || LPAD((n * 10 + k)::text, 12, '0'))::uuid, ('00000000-0000-4000-8000-' || LPAD(n::text, 12, '0'))::uuid,
    (ARRAY['Potong rambut', 'Konsultasi', 'Perawatan lengkap'])[k], 60, (ARRAY[50000, 0, 250000])[k], k
FROM generate_series(1, 500) n, generate_series(1, 3) k;

-- Business 1 has twenty people, the others one or two.
INSERT INTO staff (id, provider_id, name, sort_order)
SELECT ('00000000-0000-4000-a000-' || LPAD((n * 100 + k)::text, 12, '0'))::uuid, ('00000000-0000-4000-8000-' || LPAD(n::text, 12, '0'))::uuid, CASE WHEN k = 1 AND n % 2 = 1 AND n > 1 THEN '' ELSE 'Orang ' || k END, k
FROM generate_series(1, 500) n, LATERAL generate_series(1, CASE WHEN n = 1 THEN 20 ELSE 1 + (n + 1) % 2 END) k;
INSERT INTO staff_services (staff_id, service_id, provider_id) SELECT s.id, v.id, s.provider_id FROM staff s JOIN services v USING (provider_id);
INSERT INTO availability_schedules (provider_id, staff_id, day_of_week, start_time, end_time)
SELECT provider_id, id, d, '09:00', '17:00' FROM staff, generate_series(1, 6) d;

-- Every person: bookings on two-hour steps from a year ago to forty days ahead.
CREATE TEMP TABLE plan AS
SELECT ROW_NUMBER() OVER () AS id, s.id AS staff_id, s.provider_id, 502 + floor(random() * 20000)::int AS user_id,
    (CURRENT_DATE - 365 + (i * 405 / per)::int) AS day, ('09:00'::time + (i % 4) * INTERVAL '2 hours') AS start_time, 1 + floor(random() * 3)::int AS service, random() AS luck
FROM (SELECT *, CASE WHEN provider_id = '00000000-0000-4000-8000-000000000001' THEN 1000 ELSE 107 END AS per FROM staff) s, LATERAL generate_series(0, per - 1) i;

INSERT INTO bookings (id, user_id, provider_id, staff_id, service_id, service_name, customer_name, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, created_at, price, status, payment_status, cancelled_by, cancelled_at, platform_fee_bps)
SELECT p.id, p.user_id, p.provider_id, p.staff_id, v.id, v.name, u.name, p.day, p.start_time, p.start_time + INTERVAL '1 hour', t, t + INTERVAL '1 hour', t + INTERVAL '1 hour', LEAST(NOW(), t - INTERVAL '5 days'), v.price,
    x.status, CASE WHEN v.price = 0 OR x.status = 'expired' THEN 'unpaid' WHEN x.status = 'cancelled' THEN 'refunded' ELSE 'paid' END,
    CASE WHEN x.status = 'cancelled' THEN 'customer' END, CASE WHEN x.status = 'cancelled' THEN t - INTERVAL '3 days' END, 0
FROM plan p JOIN services v ON v.provider_id = p.provider_id AND v.sort_order = p.service JOIN users u ON u.id = p.user_id
CROSS JOIN LATERAL (SELECT (p.day + p.start_time) AT TIME ZONE 'Asia/Jakarta' AS t) a
CROSS JOIN LATERAL (SELECT CASE WHEN p.luck < 0.08 THEN 'cancelled' WHEN p.luck < 0.12 THEN 'expired' WHEN t > NOW() THEN 'confirmed' WHEN p.luck < 0.15 THEN 'no_show' ELSE 'completed' END AS status) x;

INSERT INTO payments (id, user_id, booking_id, order_id, amount, received_amount, status, payment_type, created_at, updated_at, paid_at)
SELECT id, user_id, id, 'load-' || id, price, CASE WHEN status = 'expired' THEN 0 ELSE price END, CASE status WHEN 'expired' THEN 'expired' WHEN 'cancelled' THEN 'refunded' ELSE 'succeeded' END, 'qris', created_at, created_at, CASE WHEN status <> 'expired' THEN created_at END
FROM bookings WHERE price > 0;
UPDATE bookings SET payment_id = id WHERE price > 0;
INSERT INTO refunds (payment_id, booking_id, refund_key, amount, reason, status, next_attempt_at, completed_at, created_at)
SELECT id, id, 'load-' || id, price, 'customer_cancelled', 'succeeded', NOW(), cancelled_at, cancelled_at FROM bookings WHERE price > 0 AND status = 'cancelled';
INSERT INTO ledger_entries (provider_id, booking_id, kind, amount, created_at)
SELECT provider_id, id, 'payment', price, created_at FROM bookings WHERE price > 0 AND status <> 'expired'
UNION ALL SELECT provider_id, id, 'refund', -price, cancelled_at FROM bookings WHERE price > 0 AND status = 'cancelled' ORDER BY 5;
INSERT INTO reviews (booking_id, provider_id, user_id, rating, comment, created_at)
SELECT id, provider_id, user_id, 3 + floor(random() * 3)::int, 'Tepat waktu dan ramah.', ends_at + INTERVAL '1 day' FROM bookings WHERE status = 'completed' AND id % 3 = 0;
UPDATE service_providers p SET rating_count = r.n, rating_avg = r.a FROM (SELECT provider_id, COUNT(*) n, AVG(rating) a FROM reviews GROUP BY 1) r WHERE r.provider_id = p.id;
INSERT INTO notifications (type, channel, deduplication_key, recipient_email, subject, template, status, attempts, booking_id, user_id, sent_at, created_at)
SELECT k, 'email', k || ':' || b.id, 'customer@load.test', 'Booking', k, 'sent', 1, b.id, b.user_id, b.created_at, b.created_at
FROM bookings b, unnest(ARRAY['booking_confirmed', 'payment_received', 'reminder_24h']) k;
INSERT INTO favorites (user_id, provider_id) SELECT DISTINCT user_id, provider_id FROM bookings WHERE id % 10 = 0;

SELECT setval(pg_get_serial_sequence(t, 'id'), 1000000) FROM unnest(ARRAY['users', 'bookings', 'payments', 'refunds']) t;
SET session_replication_role = origin;
COMMIT;
VACUUM ANALYZE;
SELECT (SELECT COUNT(*) FROM bookings) AS bookings, (SELECT COUNT(*) FROM bookings WHERE provider_id = '00000000-0000-4000-8000-000000000001') AS busiest_business,
    (SELECT COUNT(*) FROM payments) AS payments, (SELECT COUNT(*) FROM notifications) AS notifications, pg_size_pretty(pg_database_size(current_database())) AS size;
