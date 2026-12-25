package report

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"time"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// formula finds a character that starts a formula, at the beginning of a cell
// or after anything a spreadsheet may take for the start of the next one.
var formula = regexp.MustCompile(`(^|[;,|\t\r\n])(\s*)([=+\-@])`)

// cell makes text from outside safe to open in a spreadsheet, whatever
// separator that spreadsheet expects.
func cell(s string) string { return formula.ReplaceAllString(s, "$1$2'$3") }

// column headers per language, Indonesian first.
type header struct{ id, en string }

func headers(locale string, in []header) []string {
	out := make([]string, len(in))
	for i, h := range in {
		out[i] = h.id
		if locale == "en" {
			out[i] = h.en
		}
	}
	return out
}

// write turns query results into CSV row by row, so an export of any size needs
// little memory. It must not wait for a client: the query holds a database
// connection. Indonesian spreadsheets separate columns with semicolons.
func write[T any](s *Service, ctx context.Context, w io.Writer, locale string, head []string, query string, args map[string]any, line func(*T) []string) error {
	rows, err := s.db.WithContext(ctx).Raw(query, args).Rows()
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	defer rows.Close()
	// Excel needs the byte order mark to recognise UTF-8.
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return err
	}
	out := csv.NewWriter(w)
	out.UseCRLF = true
	if locale != "en" {
		out.Comma = ';'
	}
	if err := out.Write(head); err != nil {
		return err
	}
	for rows.Next() {
		var row T
		if err := s.db.ScanRows(rows, &row); err != nil {
			return fmt.Errorf("export: %w", err)
		}
		if err := out.Write(line(&row)); err != nil {
			return err
		}
	}
	out.Flush()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("export: %w", err)
	}
	return out.Error()
}

type bookingRow struct {
	ID                                       uint
	BookingDate                              time.Time
	StartTime, EndTime                       string
	ServiceName, CustomerName, CustomerPhone string
	StaffName                                string
	Status, PaymentStatus, Source            string
	CustomerNotes                            string
	Price                                    int64
}

// ExportBookings writes a provider's appointments as CSV. An empty status
// selects all of them.
func (s *Service) ExportBookings(ctx context.Context, w io.Writer, p *models.ServiceProvider, r Range, status, locale string) error {
	head := headers(locale, []header{{"Nomor", "Number"}, {"Tanggal", "Date"}, {"Mulai", "Start"}, {"Selesai", "End"}, {"Zona", "Zone"}, {"Layanan", "Service"},
		{"Dengan", "With"}, {"Pelanggan", "Customer"}, {"Telepon", "Phone"}, {"Status", "Status"}, {"Pembayaran", "Payment"}, {"Sumber", "Source"}, {"Harga (Rp)", "Price (IDR)"}, {"Catatan", "Notes"}})
	zone := localtime.Label(p.Timezone)
	return write(s, ctx, w, locale, head, `SELECT b.id, booking_date, TO_CHAR(start_time, 'HH24:MI') AS start_time, TO_CHAR(end_time, 'HH24:MI') AS end_time, service_name, s.name AS staff_name,
			customer_name, customer_phone, status, payment_status, source, customer_notes, price
		FROM bookings b JOIN staff s ON s.id = b.staff_id
		WHERE b.provider_id = @provider AND b.deleted_at IS NULL AND NOT is_offer AND booking_date BETWEEN @from AND @to AND (@status = '' OR status = @status)
		ORDER BY starts_at, b.id`, r.args(map[string]any{"provider": p.ID, "status": status}), func(b *bookingRow) []string {
		return []string{strconv.FormatUint(uint64(b.ID), 10), b.BookingDate.Format(localtime.DateLayout), b.StartTime, b.EndTime, zone, cell(b.ServiceName),
			cell(b.StaffName), cell(b.CustomerName), cell(b.CustomerPhone), b.Status, b.PaymentStatus, b.Source, strconv.FormatInt(b.Price, 10), cell(b.CustomerNotes)}
	})
}

type earningRow struct {
	At           time.Time
	Kind         string
	BookingID    uint
	OrderID      string
	ServiceName  string
	CustomerName string
	Amount       int64
}

// ExportEarnings writes the money movements of a provider: payments received,
// refunds owed or paid, discounts Temu.in bears, its fee, and payouts, by the
// date they happened.
func (s *Service) ExportEarnings(ctx context.Context, w io.Writer, p *models.ServiceProvider, r Range, locale string) error {
	head := headers(locale, []header{{"Waktu", "Time"}, {"Zona", "Zone"}, {"Jenis", "Type"}, {"Nomor booking", "Booking number"}, {"Nomor order", "Order number"},
		{"Layanan", "Service"}, {"Pelanggan", "Customer"}, {"Jumlah (Rp)", "Amount (IDR)"}})
	kinds := map[string]string{"payment": "Pembayaran", "refund": "Pengembalian dana", "subsidy": "Diskon ditanggung Temu.in", "fee": "Biaya Temu.in", "payout": "Pencairan saldo"}
	if locale == "en" {
		kinds = map[string]string{"payment": "Payment", "refund": "Refund", "subsidy": "Discount borne by Temu.in", "fee": "Temu.in fee", "payout": "Payout"}
	}
	zone, loc := localtime.Label(p.Timezone), localtime.Location(p.Timezone)
	args := map[string]any{"provider": p.ID, "start": localtime.Instant(r.From, time.Time{}, p.Timezone), "end": localtime.Instant(r.To.AddDate(0, 0, 1), time.Time{}, p.Timezone)}
	return write(s, ctx, w, locale, head, `SELECT * FROM (
			SELECT y.paid_at AS at, 'payment' AS kind, b.id AS booking_id, y.order_id, b.service_name, b.customer_name, y.received_amount AS amount
			FROM payments y JOIN bookings b ON b.id = y.booking_id
			WHERE b.provider_id = @provider AND y.status IN ('succeeded', 'refunded') AND y.paid_at >= @start AND y.paid_at < @end
			UNION ALL
			SELECT r.created_at, 'refund', b.id, y.order_id, b.service_name, b.customer_name, -r.amount
			FROM refunds r JOIN payments y ON y.id = r.payment_id JOIN bookings b ON b.id = r.booking_id
			WHERE b.provider_id = @provider AND r.status <> 'dismissed' AND r.created_at >= @start AND r.created_at < @end
			UNION ALL
			SELECT e.created_at, e.kind, COALESCE(b.id, 0), '', COALESCE(b.service_name, ''), COALESCE(b.customer_name, ''), e.amount
			FROM ledger_entries e LEFT JOIN bookings b ON b.id = e.booking_id
			WHERE e.provider_id = @provider AND e.kind IN ('subsidy', 'fee', 'payout') AND e.created_at >= @start AND e.created_at < @end
		) t ORDER BY at, booking_id, kind`, args, func(e *earningRow) []string {
		number := ""
		if e.BookingID != 0 {
			number = strconv.FormatUint(uint64(e.BookingID), 10)
		}
		return []string{e.At.In(loc).Format("2006-01-02 15:04"), zone, kinds[e.Kind], number, cell(e.OrderID),
			cell(e.ServiceName), cell(e.CustomerName), strconv.FormatInt(e.Amount, 10)}
	})
}
