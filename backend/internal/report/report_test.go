package report_test

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/report"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func span(t *testing.T, from, to string) report.Range {
	return report.Range{From: testutil.MustDate(t, from), To: testutil.MustDate(t, to)}
}

// scenario is a paid booking (150000), a refunded one, one kept after the
// cutoff (150000), a free one and two manual ones, of which one is cancelled.
func scenario(t *testing.T) *testworld.World {
	w := testworld.New(t)
	w.BookPaid(testworld.Tomorrow, "10:00")
	refunded := w.BookPaid(testworld.NextWeek, "10:00")
	late := w.BookPaid(testworld.Today, "12:00")
	for _, b := range []*models.Booking{refunded, late} {
		if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
			t.Fatal(err)
		}
	}
	w.Book(w.Free, testworld.Tomorrow, "14:00")
	manual := func(start, name string, price int64) *models.Booking {
		b, err := w.Bookings.CreateManual(w.Ctx, booking.ManualInput{ProviderID: w.Provider.ID, ServiceID: w.Free.ID, CustomerName: name, CustomerPhone: "+62811", Notes: "x;=cmd|' /C calc'!A0", Date: testutil.MustDate(t, testworld.Tomorrow),
			Start: testutil.MustClock(t, start), Price: &price})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	manual("16:00", "=cmd|'/c calc'!A1", 50000)
	dropped := manual("16:30", "Tetangga", 70000)
	if err := w.Bookings.Cancel(w.Ctx, dropped.ID, models.CancelledByProvider, "x"); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestAnalytics(t *testing.T) {
	w := scenario(t)
	s := report.NewService(w.DB)
	got, err := s.Provider(w.Ctx, w.Provider.ID, span(t, testworld.Today, testworld.NextWeek))
	if err != nil {
		t.Fatal(err)
	}
	want := report.Totals{Bookings: 3, Upcoming: 3, Cancelled: 3, Customers: 2, OnlineRevenue: 300000, ManualRevenue: 50000}
	if got.Totals != want {
		t.Errorf("totals = %+v, want %+v", got.Totals, want)
	}
	if len(got.Days) != 8 || got.Days[0] != (report.Day{Date: testworld.Today, Revenue: 150000}) || got.Days[1] != (report.Day{Date: testworld.Tomorrow, Bookings: 3, Revenue: 200000}) || got.Days[7].Revenue != 0 {
		t.Errorf("days = %+v", got.Days)
	}
	if len(got.Services) != 2 || got.Services[0].ServiceName != w.Free.Name || got.Services[0].Bookings != 2 || got.Services[1].Revenue != 300000 {
		t.Errorf("services = %+v", got.Services)
	}
	if got, err := s.Provider(w.Ctx, w.Provider.ID, span(t, testworld.NextWeek, testworld.NextWeek)); err != nil || got.Totals.OnlineRevenue != 0 || got.Totals.Cancelled != 1 {
		t.Errorf("refunded money counts: %+v %v", got, err)
	}
}

func TestCustomers(t *testing.T) {
	w := scenario(t)
	s := report.NewService(w.DB)
	all, total, err := s.Customers(w.Ctx, w.Provider.ID, "", 1, 10)
	if err != nil || total != 2 {
		t.Fatalf("customers = %+v (%d) %v", all, total, err)
	}
	if online := all[1]; online.Name != "Budi" || !online.HasAccount || online.Bookings != 2 || online.NextVisitAt == nil || online.LastVisitAt != nil {
		t.Errorf("online customer = %+v", online)
	}
	if walkIn := all[0]; walkIn.HasAccount || walkIn.Phone != "+62811" {
		t.Errorf("walk-in = %+v", walkIn)
	}
	if _, total, _ := s.Customers(w.Ctx, w.Provider.ID, "budi", 1, 10); total != 1 {
		t.Errorf("search found %d", total)
	}
	if _, total, _ := s.Customers(w.Ctx, w.Provider.ID, "%", 1, 10); total != 0 {
		t.Errorf("a percent sign found %d", total)
	}
}

func TestExports(t *testing.T) {
	w := scenario(t)
	s := report.NewService(w.DB)
	read := func(write func(*bytes.Buffer) error) [][]string {
		t.Helper()
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			t.Fatal(err)
		}
		raw, ok := strings.CutPrefix(buf.String(), "\uFEFF")
		if !ok {
			t.Error("no byte order mark")
		}
		reader := csv.NewReader(strings.NewReader(raw))
		if strings.HasPrefix(raw, "Nomor;") {
			reader.Comma = ';'
		}
		rows, err := reader.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	r := span(t, testworld.Today, testworld.NextWeek)
	rows := read(func(b *bytes.Buffer) error {
		return s.ExportBookings(w.Ctx, b, w.Provider, r, "", "id")
	})
	if len(rows) != 7 || rows[0][1] != "Tanggal" {
		t.Fatalf("%d rows, header %v", len(rows), rows[0])
	}
	if first := rows[1]; first[1] != testworld.Today || first[2] != "12:00" || first[4] != "WIB" || first[12] != "150000" {
		t.Errorf("first row = %v", first)
	}
	for _, row := range rows[1:] {
		for _, value := range row {
			// Spreadsheets with other settings split at other separators.
			for _, part := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(";,|\t", r) }) {
				if strings.ContainsAny(part[:min(1, len(part))], "=+-@") {
					t.Errorf("%q would run as a formula", value)
				}
			}
		}
	}
	if rows := read(func(b *bytes.Buffer) error {
		return s.ExportBookings(w.Ctx, b, w.Provider, r, "cancelled", "en")
	}); len(rows) != 4 || rows[0][1] != "Date" {
		t.Errorf("cancelled bookings = %v", rows)
	}

	// Money is listed when it moved, which is now by the database's clock.
	w.DB.Exec("UPDATE refunds SET created_at = '2030-01-07 02:00:00+00'")
	rows = read(func(b *bytes.Buffer) error { return s.ExportEarnings(w.Ctx, b, w.Provider, r, "en") })
	var sum int64
	for _, row := range rows[1:] {
		var n int64
		if _, err := fmt.Sscan(row[7], &n); err != nil {
			t.Fatal(err)
		}
		sum += n
	}
	if len(rows) != 5 || sum != 300000 {
		t.Errorf("earnings add up to %d in %v", sum, rows)
	}
}

// A long export must be complete.
func TestLongExport(t *testing.T) {
	w := testworld.New(t)
	if err := w.DB.Exec(`INSERT INTO bookings (provider_id, staff_id, service_name, price, customer_name, booking_date, start_time, end_time, starts_at, ends_at, blocked_until, status, payment_status, source)
		SELECT ?, (SELECT id FROM staff LIMIT 1), 'S', 1, 'C', DATE '2030-01-07', '09:00', '10:00', TIMESTAMPTZ '2030-01-07 02:00+00', TIMESTAMPTZ '2030-01-07 03:00+00', TIMESTAMPTZ '2030-01-07 03:00+00', 'cancelled', 'not_required', 'manual'
		FROM generate_series(1, 1200)`, w.Provider.ID).Error; err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := report.NewService(w.DB).ExportBookings(w.Ctx, &buf, w.Provider, span(t, testworld.Today, testworld.Today), "", "id"); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(buf.String(), "\r\n"); lines != 1201 {
		t.Errorf("%d lines", lines)
	}
}

func TestOverview(t *testing.T) {
	w := scenario(t)
	// Rows are stamped by the database, so the period is around now.
	today := time.Now().UTC()
	r := report.Range{From: time.Date(today.Year(), today.Month(), today.Day()-1, 0, 0, 0, 0, time.UTC), To: time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, time.UTC)}
	w.DB.Exec("UPDATE payments SET paid_at = NOW() WHERE paid_at IS NOT NULL")
	w.DB.Exec("UPDATE refunds SET status = 'manual_required'")
	w.DB.Model(w.Provider).Update("status", models.ProviderPending)
	got, err := report.NewService(w.DB).Overview(w.Ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.NewUsers != 2 || got.NewProviders != 1 || got.Bookings != 6 || got.Received != 450000 || got.Refunded != 0 || got.Waiting.Providers != 1 || got.Waiting.Refunds != 1 {
		t.Errorf("overview = %+v", got)
	}
	var bookings, revenue int64
	for _, d := range got.Days {
		bookings, revenue = bookings+d.Bookings, revenue+d.Revenue
	}
	if len(got.Days) != 3 || bookings != 6 || revenue != 450000 {
		t.Errorf("days = %+v", got.Days)
	}
}
