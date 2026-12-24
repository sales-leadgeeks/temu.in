package notification

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// detail is one labelled line of an email.
type detail struct{ Label, Value string }

// content is an email before layout. Paragraphs and details are plain text;
// the HTML layout escapes them.
type content struct {
	Subject    string
	Heading    string
	Paragraphs []string
	Details    []detail
	Action     string
	ActionURL  string
	Footnote   string
}

// lang picks between Indonesian (the default) and English.
type lang bool

func (en lang) t(id, english string) string {
	if en {
		return english
	}
	return id
}

var monthsID = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
var daysID = [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}

func (en lang) date(iso string) string {
	d, err := time.Parse(localtime.DateLayout, iso)
	if err != nil {
		return iso
	}
	if en {
		return d.Format("Monday, 2 January 2006")
	}
	return fmt.Sprintf("%s, %d %s %d", daysID[d.Weekday()], d.Day(), monthsID[d.Month()-1], d.Year())
}

// rupiah formats an amount as Indonesian and English readers both expect:
// "Rp150.000".
func rupiah(amount string) string {
	n, err := strconv.ParseInt(amount, 10, 64)
	if err != nil {
		return amount
	}
	digits := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return "Rp" + b.String()
}

func (en lang) bookingDetails(d map[string]string, forProvider bool) []detail {
	out := []detail{{en.t("Layanan", "Service"), d["service_name"]}}
	if forProvider {
		out = append(out, detail{en.t("Pelanggan", "Customer"), d["customer_name"]})
	} else {
		out = append(out, detail{en.t("Penyedia", "Provider"), d["business_name"]}, detail{en.t("Alamat", "Address"), d["address"]})
	}
	out = append(out,
		detail{en.t("Tanggal", "Date"), en.date(d["date"])},
		detail{en.t("Waktu", "Time"), fmt.Sprintf("%s-%s %s", d["start_time"], d["end_time"], d["zone"])})
	if d["price"] != "" {
		out = append(out, detail{en.t("Harga", "Price"), rupiah(d["price"])})
	}
	if forProvider && d["notes"] != "" {
		out = append(out, detail{en.t("Catatan pelanggan", "Customer note"), d["notes"]})
	}
	return append(out, detail{en.t("Nomor booking", "Booking number"), "#" + d["booking_id"]})
}

// compose writes the text of one message type.
func compose(kind string, en lang, d map[string]string) (content, error) {
	business, customer := d["business_name"], d["customer_name"]
	c := content{ActionURL: d["link"]}
	viewBooking := en.t("Lihat booking", "View booking")
	switch kind {
	case models.NotificationTypeBookingConfirmationCustomer:
		c.Subject = en.t("Booking dikonfirmasi: ", "Booking confirmed: ") + business
		c.Heading = en.t("Booking Anda dikonfirmasi", "Your booking is confirmed")
		c.Paragraphs = []string{en.t("Sampai jumpa di "+business+".", "See you at "+business+".")}
		c.Details, c.Action = en.bookingDetails(d, false), viewBooking
	case models.NotificationTypeBookingConfirmationProvider:
		c.Subject = en.t("Booking baru: ", "New booking: ") + customer
		c.Heading = en.t("Anda mendapat booking baru", "You have a new booking")
		c.Details, c.Action = en.bookingDetails(d, true), viewBooking
	case models.NotificationTypeBookingCancellationCustomer:
		c.Subject = en.t("Booking dibatalkan: ", "Booking cancelled: ") + business
		c.Heading = en.t("Booking Anda dibatalkan", "Your booking was cancelled")
		switch d["cancelled_by"] {
		case models.CancelledByProvider:
			c.Paragraphs = append(c.Paragraphs, en.t(business+" membatalkan booking ini.", business+" cancelled this booking."))
		case models.CancelledByAdmin, models.CancelledBySystem:
			c.Paragraphs = append(c.Paragraphs, en.t("Tim Temu.in membatalkan booking ini.", "The Temu.in team cancelled this booking."))
		}
		if d["reason"] != "" {
			c.Paragraphs = append(c.Paragraphs, en.t("Alasan: ", "Reason: ")+d["reason"])
		}
		switch {
		case d["refund"] != "" && d["refund"] != "0":
			c.Paragraphs = append(c.Paragraphs, en.t("Kami mengembalikan "+rupiah(d["refund"])+" ke metode pembayaran Anda. Kami akan mengirim email lagi setelah selesai.",
				"We are refunding "+rupiah(d["refund"])+" to your payment method and will email you when it is done."))
		case d["payment_status"] == models.BookingPaymentPaid:
			c.Paragraphs = append(c.Paragraphs, en.t("Pembatalan dilakukan setelah batas waktu, jadi pembayaran tidak dikembalikan.",
				"The cancellation was made after the deadline, so the payment is not refunded."))
		}
		c.Details, c.Action = en.bookingDetails(d, false), viewBooking
	case models.NotificationTypeBookingCancellationProvider:
		c.Subject = en.t("Booking dibatalkan: ", "Booking cancelled: ") + customer
		c.Heading = en.t("Sebuah booking dibatalkan", "A booking was cancelled")
		c.Paragraphs = []string{en.t("Waktunya kembali tersedia untuk pelanggan lain.", "The time is available to other customers again.")}
		if d["reason"] != "" {
			c.Paragraphs = append(c.Paragraphs, en.t("Alasan: ", "Reason: ")+d["reason"])
		}
		c.Details, c.Action = en.bookingDetails(d, true), viewBooking
	case models.NotificationTypeBookingRescheduledCustomer, models.NotificationTypeBookingRescheduledProvider:
		forProvider := kind == models.NotificationTypeBookingRescheduledProvider
		who := business
		if forProvider {
			who = customer
		}
		c.Subject = en.t("Jadwal booking diubah: ", "Booking rescheduled: ") + who
		c.Heading = en.t("Jadwal booking diubah", "The booking has a new time")
		c.Paragraphs = []string{en.t("Jadwal lama: ", "Previous time: ") + en.date(d["previous_date"]) + ", " + d["previous_start"] + " " + d["zone"]}
		c.Details, c.Action = en.bookingDetails(d, forProvider), viewBooking
	case models.NotificationTypeBookingExpired:
		c.Subject = en.t("Booking kedaluwarsa: ", "Booking expired: ") + business
		c.Heading = en.t("Waktu pembayaran habis", "The payment window has ended")
		c.Paragraphs = []string{en.t("Kami belum menerima pembayaran, jadi jadwal ini tidak lagi ditahan untuk Anda. Anda bisa membuat booking baru kapan saja.",
			"We did not receive a payment, so the time is no longer held for you. You can make a new booking whenever you like.")}
		c.Details, c.Action = en.bookingDetails(d, false), en.t("Pilih jadwal lain", "Choose another time")
	case models.NotificationTypeBookingReminderCustomer:
		c.Subject = en.t("Pengingat: ", "Reminder: ") + business + ", " + en.date(d["date"]) + " " + d["start_time"] + " " + d["zone"]
		c.Heading = en.t("Janji temu Anda sebentar lagi", "Your appointment is coming up")
		c.Details, c.Action = en.bookingDetails(d, false), viewBooking
	case models.NotificationTypeBookingReminderProvider:
		c.Subject = en.t("Pengingat: ", "Reminder: ") + customer + ", " + en.date(d["date"]) + " " + d["start_time"] + " " + d["zone"]
		c.Heading = en.t("Janji temu berikutnya", "Upcoming appointment")
		c.Details, c.Action = en.bookingDetails(d, true), viewBooking
	case models.NotificationTypePaymentReceipt:
		c.Subject = en.t("Bukti pembayaran ", "Payment receipt ") + rupiah(d["amount"])
		c.Heading = en.t("Pembayaran diterima", "Payment received")
		c.Details = append([]detail{{en.t("Jumlah", "Amount"), rupiah(d["amount"])}, {en.t("Nomor order", "Order number"), d["order_id"]}}, en.bookingDetails(d, false)...)
		c.Action = viewBooking
	case models.NotificationTypeRefundStarted:
		c.Subject = en.t("Pengembalian dana diproses: ", "Refund in progress: ") + rupiah(d["amount"])
		c.Heading = en.t("Kami mengembalikan pembayaran Anda", "We are refunding your payment")
		if d["refund_reason"] == models.RefundReasonDuplicatePayment {
			c.Paragraphs = []string{en.t("Booking ini sudah dibayar sebelumnya. Pembayaran kedua dikembalikan penuh.", "This booking was already paid. The second payment is refunded in full.")}
		} else {
			c.Paragraphs = []string{en.t("Pembayaran Anda masuk setelah waktunya habis dan jadwal itu sudah tidak tersedia. Seluruh pembayaran dikembalikan.",
				"Your payment arrived after the deadline and the time was no longer available. It is refunded in full.")}
		}
		c.Details, c.Action = en.bookingDetails(d, false), viewBooking
	case models.NotificationTypeRefundCompleted:
		c.Subject = en.t("Dana dikembalikan: ", "Refund completed: ") + rupiah(d["amount"])
		c.Heading = en.t("Dana Anda sudah dikembalikan", "Your refund is complete")
		c.Paragraphs = []string{en.t("Kami mengembalikan "+rupiah(d["amount"])+". Bank atau dompet digital Anda mungkin perlu beberapa hari untuk menampilkannya.",
			"We returned "+rupiah(d["amount"])+". Your bank or wallet may need a few days to show it.")}
		if d["reference"] != "" {
			c.Details = append(c.Details, detail{en.t("Referensi transfer", "Transfer reference"), d["reference"]})
		}
		c.Details, c.Action = append(c.Details, en.bookingDetails(d, false)...), viewBooking
	case models.NotificationTypePasswordReset:
		c.Subject = en.t("Atur ulang kata sandi Temu.in", "Reset your Temu.in password")
		c.Heading = en.t("Atur ulang kata sandi", "Reset your password")
		c.Paragraphs = []string{en.t("Tautan ini berlaku selama 1 jam dan hanya bisa dipakai sekali.", "This link works once and expires in 1 hour.")}
		c.Action = en.t("Buat kata sandi baru", "Choose a new password")
		c.Footnote = en.t("Jika Anda tidak memintanya, abaikan email ini. Kata sandi Anda tidak berubah.", "If you did not ask for this, ignore this email. Your password has not changed.")
	case models.NotificationTypeEmailVerification:
		c.Subject = en.t("Verifikasi email Temu.in Anda", "Verify your Temu.in email")
		c.Heading = en.t("Verifikasi email Anda", "Verify your email")
		c.Paragraphs = []string{en.t("Verifikasi diperlukan sebelum Anda bisa membuat booking. Tautan ini berlaku selama 24 jam.", "You need a verified email to make a booking. This link expires in 24 hours.")}
		c.Action = en.t("Verifikasi email", "Verify email")
		c.Footnote = en.t("Jika Anda tidak membuat akun Temu.in, abaikan email ini.", "If you did not create a Temu.in account, ignore this email.")
	default:
		return content{}, fmt.Errorf("unknown notification template %q", kind)
	}
	return c, nil
}

// layout uses tables and inline styles because email clients need them.
var layout = template.Must(template.New("email").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.C.Subject}}</title></head>
<body style="margin:0;padding:0;background:#f4f1ec;color:#1f2a2e;font-family:-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f1ec"><tr><td align="center" style="padding:24px 12px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#ffffff;border-radius:12px">
<tr><td style="padding:24px 28px 0;font-size:18px;font-weight:700;color:#0f5c57">Temu.in</td></tr>
<tr><td style="padding:16px 28px 28px;font-size:16px;line-height:1.5">
<h1 style="margin:0 0 16px;font-size:22px;line-height:1.3">{{.C.Heading}}</h1>
<p style="margin:0 0 12px">{{.Greeting}}</p>
{{range .C.Paragraphs}}<p style="margin:0 0 12px">{{.}}</p>
{{end}}{{if .C.Details}}<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:16px 0;border-top:1px solid #e4dfd6">
{{range .C.Details}}<tr><td style="padding:8px 12px 8px 0;border-bottom:1px solid #e4dfd6;color:#57656a;font-size:14px;vertical-align:top;white-space:nowrap">{{.Label}}</td><td style="padding:8px 0;border-bottom:1px solid #e4dfd6;font-size:15px">{{.Value}}</td></tr>
{{end}}</table>
{{end}}{{if .C.ActionURL}}<p style="margin:24px 0"><a href="{{.C.ActionURL}}" style="display:inline-block;padding:12px 20px;background:#0f5c57;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600">{{.C.Action}}</a></p>
<p style="margin:0 0 12px;font-size:13px;color:#57656a;word-break:break-all">{{.C.ActionURL}}</p>
{{end}}{{if .C.Footnote}}<p style="margin:16px 0 0;font-size:14px;color:#57656a">{{.C.Footnote}}</p>{{end}}
</td></tr></table></td></tr></table></body></html>`))

// RenderNotification turns a stored event into the message to deliver, in the
// recipient's language.
func RenderNotification(n models.Notification) (EmailMessage, error) {
	data := map[string]string{}
	if n.Payload != "" {
		if err := json.Unmarshal([]byte(n.Payload), &data); err != nil {
			return EmailMessage{}, fmt.Errorf("decode notification payload: %w", err)
		}
	}
	en := lang(n.Locale == "en")
	c, err := compose(n.Template, en, data)
	if err != nil {
		return EmailMessage{}, err
	}
	c.Details = slices.DeleteFunc(c.Details, func(d detail) bool { return d.Value == "" })
	greeting := en.t("Halo,", "Hello,")
	if n.RecipientName != "" {
		greeting = en.t("Halo ", "Hello ") + n.RecipientName + ","
	}

	var html bytes.Buffer
	if err := layout.Execute(&html, struct {
		Lang, Greeting string
		C              content
	}{en.t("id", "en"), greeting, c}); err != nil {
		return EmailMessage{}, fmt.Errorf("render email: %w", err)
	}

	var text strings.Builder
	fmt.Fprintf(&text, "%s\n\n%s\n", c.Heading, greeting)
	for _, p := range c.Paragraphs {
		fmt.Fprintf(&text, "\n%s\n", p)
	}
	if len(c.Details) > 0 {
		text.WriteByte('\n')
		for _, d := range c.Details {
			fmt.Fprintf(&text, "%s: %s\n", d.Label, d.Value)
		}
	}
	if c.ActionURL != "" {
		fmt.Fprintf(&text, "\n%s:\n%s\n", c.Action, c.ActionURL)
	}
	if c.Footnote != "" {
		fmt.Fprintf(&text, "\n%s\n", c.Footnote)
	}
	return EmailMessage{To: n.RecipientEmail, ToName: n.RecipientName, Subject: c.Subject, Text: text.String(), HTML: html.String()}, nil
}
