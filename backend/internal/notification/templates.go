package notification

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"temu.in/backend/internal/ics"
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
	if d["staff_name"] != "" {
		out = append(out, detail{en.t("Dengan", "With"), d["staff_name"]})
	}
	out = append(out,
		detail{en.t("Tanggal", "Date"), en.date(d["date"])},
		detail{en.t("Waktu", "Time"), fmt.Sprintf("%s-%s %s", d["start_time"], d["end_time"], d["zone"])})
	if d["also"] != "" {
		var dates []string
		for _, iso := range strings.Split(d["also"], ",") {
			dates = append(dates, en.date(iso))
		}
		label := en.t("Juga pada", "Also on")
		switch d["also_state"] {
		case alsoReserved:
			label = en.t("Ditahan, belum dibayar", "Reserved, not paid yet")
		case alsoCancelled:
			label = en.t("Juga dibatalkan", "Also cancelled")
		case alsoMoved:
			label = en.t("Juga dipindah ke", "Also moved to")
		case alsoExpired:
			label = en.t("Juga berakhir", "Also ended")
		}
		out = append(out, detail{label, strings.Join(dates, "; ")})
	}
	if d["discount"] != "" {
		out = append(out, detail{en.t("Diskon", "Discount"), rupiah(d["discount"])})
	}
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
		if d["also_state"] == alsoReserved {
			c.Paragraphs = append(c.Paragraphs, en.t("Janji temu berikutnya sudah kami tahan. Bayar masing-masing sebelum batas waktunya; kami ingatkan lewat email.",
				"The later appointments are held for you. Pay for each one before its deadline; we will remind you by email."))
		}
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
		if d["released"] != "" {
			c.Paragraphs = append(c.Paragraphs, en.t("Janji temu berikutnya dalam seri ini belum dibayar. Bayar dalam 30 menit jika Anda tetap menginginkannya; setelah itu waktunya dilepas.",
				"The later appointments of this series are not paid yet. Pay within 30 minutes if you still want them; after that they are released."))
		}
		c.Details, c.Action = en.bookingDetails(d, false), viewBooking
	case models.NotificationTypeBookingCancellationProvider:
		c.Subject = en.t("Booking dibatalkan: ", "Booking cancelled: ") + customer
		c.Heading = en.t("Sebuah booking dibatalkan", "A booking was cancelled")
		c.Paragraphs = []string{en.t("Waktunya kembali tersedia untuk pelanggan lain.", "The time is available to other customers again.")}
		if d["unpaid"] != "" {
			c.Paragraphs = append(c.Paragraphs, en.t("Janji temu berulang ini tidak dibayar sampai batas waktunya.", "This repeating appointment was not paid before its deadline."))
		}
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
	case models.NotificationTypeBookingAssignedCustomer:
		c.Subject = en.t("Janji temu Anda dengan orang lain: ", "Somebody else takes your appointment: ") + business
		c.Heading = en.t("Janji temu Anda bersama ", "Your appointment is with ") + d["staff_name"]
		c.Paragraphs = []string{en.t("Waktu, layanan, dan harganya tetap sama. Jika tidak cocok, Anda masih bisa memindah jadwal atau membatalkannya di halaman booking.",
			"The time, service and price stay the same. If this does not suit you, you can still move or cancel it on the booking page.")}
		c.Details, c.Action = en.bookingDetails(d, false), viewBooking
	case models.NotificationTypePaymentDue:
		until := en.date(d["until_date"]) + ", " + d["until_time"] + " " + d["zone"]
		c.Subject = en.t("Bayar janji temu berikutnya: ", "Pay for your next appointment: ") + business
		c.Heading = en.t("Janji temu berikutnya belum dibayar", "Your next appointment is not paid yet")
		c.Paragraphs = []string{en.t("Waktu ini ditahan untuk Anda sampai "+until+". Setelah itu janji temu ini dilepas.",
			"This time is held for you until "+until+". After that the appointment is released.")}
		c.Details, c.Action = en.bookingDetails(d, false), en.t("Bayar sekarang", "Pay now")
	case models.NotificationTypeWaitlistOffer:
		until := en.date(d["until_date"]) + ", " + d["until_time"] + " " + d["zone"]
		c.Subject = en.t("Ada waktu kosong untuk Anda: ", "A time is free for you: ") + business
		c.Heading = en.t("Ada waktu kosong untuk Anda", "A time is free for you")
		c.Paragraphs = []string{en.t("Kami menahan waktu ini sampai "+until+". Setelah itu waktu ini ditawarkan ke orang berikutnya di daftar tunggu.",
			"We hold this time for you until "+until+". After that it goes to the next person on the waitlist.")}
		c.Details, c.Action = en.bookingDetails(d, false), en.t("Ambil waktu ini", "Take this time")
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
	case models.NotificationTypePasswordChanged:
		c.Subject = en.t("Kata sandi Temu.in Anda diubah", "Your Temu.in password was changed")
		c.Heading = en.t("Kata sandi Anda diubah", "Your password was changed")
		c.Paragraphs = []string{en.t("Perangkat lain sudah dikeluarkan dari akun Anda.", "Other devices have been signed out of your account.")}
		c.Action = en.t("Atur ulang kata sandi", "Reset password")
		c.Footnote = en.t("Jika bukan Anda yang mengubahnya, segera atur ulang kata sandi Anda.", "If you did not do this, reset your password right away.")
	case models.NotificationTypeSecurityChanged:
		switch d["what"] {
		case models.SecurityTwoFactorOff:
			c.Heading = en.t("Verifikasi dua langkah dimatikan", "Two-factor authentication is off")
			c.Paragraphs = []string{en.t("Akun Anda sekarang hanya dilindungi kata sandi.", "Your account is now protected by your password only.")}
		case models.SecurityGoogleLinked:
			c.Heading = en.t("Akun Google terhubung", "Google account linked")
			c.Paragraphs = []string{en.t("Mulai sekarang akun Google Anda bisa dipakai untuk masuk ke Temu.in.", "From now on your Google account can be used to sign in to Temu.in.")}
		case models.SecurityBankAccount:
			c.Heading = en.t("Rekening pencairan diubah", "Your payout account was changed")
			c.Paragraphs = []string{en.t("Mulai sekarang saldo usaha Anda ditransfer ke rekening yang baru.", "From now on the balance of your business is transferred to the new account.")}
		case models.SecurityGoogleUnlinked:
			c.Heading = en.t("Akun Google dilepas", "Google account unlinked")
			c.Paragraphs = []string{en.t("Akun Google itu tidak bisa lagi dipakai untuk masuk ke Temu.in.", "That Google account can no longer be used to sign in to Temu.in.")}
		case models.SecurityRecoveryCodeUsed:
			c.Heading = en.t("Kode pemulihan dipakai", "A recovery code was used")
			c.Paragraphs = []string{en.t("Seseorang masuk atau mengubah akun Anda dengan kode pemulihan. Kode itu tidak bisa dipakai lagi.", "Somebody signed in or changed your account with a recovery code. That code no longer works.")}
		default:
			c.Heading = en.t("Verifikasi dua langkah aktif", "Two-factor authentication is on")
			c.Paragraphs = []string{en.t("Mulai sekarang Anda memerlukan kode dari aplikasi autentikator untuk masuk. Perangkat lain sudah dikeluarkan.", "From now on you need a code from your authenticator app to sign in. Other devices have been signed out.")}
		}
		c.Subject = en.t("Keamanan akun Temu.in: ", "Temu.in account security: ") + c.Heading
		c.Action = en.t("Periksa keamanan akun", "Check account security")
		c.Footnote = en.t("Jika bukan Anda yang melakukannya, segera atur ulang kata sandi Anda.", "If you did not do this, reset your password right away.")
	case models.NotificationTypeAccountSuspended:
		c.Subject = en.t("Akun Temu.in Anda ditangguhkan", "Your Temu.in account is suspended")
		c.Heading = en.t("Akun Anda ditangguhkan", "Your account is suspended")
		c.Paragraphs = []string{en.t("Alasan: ", "Reason: ") + d["reason"], en.t("Balas email ini jika menurut Anda ini keliru.", "Reply to this email if you think this is a mistake.")}
	case models.NotificationTypeAccountRestored:
		c.Subject = en.t("Akun Temu.in Anda aktif kembali", "Your Temu.in account is active again")
		c.Heading = en.t("Akun Anda aktif kembali", "Your account is active again")
		c.Action = en.t("Masuk", "Sign in")
	case models.NotificationTypeAccountDeleted:
		c.Subject = en.t("Akun Temu.in Anda dihapus", "Your Temu.in account was deleted")
		c.Heading = en.t("Akun Anda sudah dihapus", "Your account has been deleted")
		c.Paragraphs = []string{en.t("Data pribadi Anda dihapus. Catatan transaksi tetap disimpan tanpa nama Anda karena diwajibkan oleh aturan pembukuan.",
			"Your personal data was erased. Transaction records are kept without your name, as bookkeeping rules require.")}
	case models.NotificationTypeProviderApplied:
		c.Subject = en.t("Pendaftaran penyedia baru: ", "New provider application: ") + business
		c.Heading = en.t("Ada pendaftaran penyedia baru", "A provider is waiting for approval")
		c.Details = []detail{{en.t("Usaha", "Business"), business}, {en.t("Pemilik", "Owner"), d["owner"]}, {en.t("Kota", "City"), d["city"]}}
		c.Action = en.t("Tinjau pendaftaran", "Review application")
	case models.NotificationTypeProviderApproved:
		c.Subject = en.t(business+" sudah tayang di Temu.in", business+" is live on Temu.in")
		c.Heading = en.t("Profil usaha Anda disetujui", "Your business profile is approved")
		c.Paragraphs = []string{en.t("Pelanggan sekarang bisa menemukan dan memesan layanan Anda. Pastikan layanan dan jam buka sudah diisi.",
			"Customers can now find and book you. Make sure your services and opening hours are filled in.")}
		c.Action = en.t("Buka dasbor", "Open dashboard")
	case models.NotificationTypeProviderRejected:
		c.Subject = en.t("Pendaftaran usaha perlu diperbaiki: ", "Your application needs changes: ") + business
		c.Heading = en.t("Pendaftaran Anda belum disetujui", "Your application was not approved yet")
		c.Paragraphs = []string{en.t("Alasan: ", "Reason: ") + d["reason"], en.t("Perbaiki profil Anda, lalu ajukan lagi dari dasbor.", "Update your profile, then submit it again from the dashboard.")}
		c.Action = en.t("Perbaiki profil", "Update profile")
	case models.NotificationTypeProviderSuspended:
		c.Subject = en.t("Profil usaha ditangguhkan: ", "Business profile suspended: ") + business
		c.Heading = en.t("Profil usaha Anda ditangguhkan", "Your business profile is suspended")
		c.Paragraphs = []string{en.t("Alasan: ", "Reason: ") + d["reason"], en.t("Pelanggan tidak bisa membuat booking baru. Booking yang sudah ada tetap berlaku.",
			"Customers cannot make new bookings. Existing bookings stay valid.")}
		c.Action = en.t("Buka dasbor", "Open dashboard")
	case models.NotificationTypePayoutReturned:
		c.Subject = en.t("Transfer saldo Anda ditolak bank", "The bank returned your payout")
		c.Heading = en.t("Transfer ke rekening Anda ditolak", "The transfer to your account was returned")
		c.Paragraphs = []string{en.t("Uangnya kembali ke saldo Anda. Periksa nomor rekening dan nama pemiliknya, lalu perbaiki bila perlu.", "The money is back in your balance. Check the account number and the holder's name, and correct them if needed.")}
		c.Details = []detail{{en.t("Jumlah", "Amount"), rupiah(d["amount"])}, {en.t("Rekening", "Account"), d["bank"]}, {en.t("Keterangan", "Note"), d["reference"]}}
		c.Action = en.t("Periksa rekening", "Check the account")
	case models.NotificationTypePayoutPaid:
		c.Subject = en.t("Saldo dicairkan: ", "Balance paid out: ") + rupiah(d["amount"])
		c.Heading = en.t("Saldo Anda sudah ditransfer", "Your balance was transferred")
		c.Details = []detail{{en.t("Jumlah", "Amount"), rupiah(d["amount"])}, {en.t("Rekening", "Account"), d["bank"]}, {en.t("Nomor referensi", "Reference"), d["reference"]}}
		c.Action = en.t("Lihat saldo", "View balance")
	case models.NotificationTypeReviewRequest:
		c.Subject = en.t("Bagaimana kunjungan Anda ke "+business+"?", "How was your visit to "+business+"?")
		c.Heading = en.t("Bagaimana kunjungan Anda?", "How was your visit?")
		c.Paragraphs = []string{en.t("Ulasan Anda membantu pelanggan lain memilih "+business+".", "Your review helps other customers choose "+business+".")}
		c.Details, c.Action = en.bookingDetails(d, false), en.t("Tulis ulasan", "Write a review")
	case models.NotificationTypeReviewReceived:
		c.Subject = en.t("Ulasan baru: ", "New review: ") + d["rating"] + "/5"
		c.Heading = en.t("Anda mendapat ulasan baru", "You have a new review")
		c.Details = []detail{{en.t("Nilai", "Rating"), d["rating"] + "/5"}, {en.t("Ulasan", "Review"), d["comment"]}, {en.t("Layanan", "Service"), d["service_name"]}}
		c.Action = en.t("Balas ulasan", "Reply")
	case models.NotificationTypeReviewReply:
		c.Subject = en.t(business+" membalas ulasan Anda", business+" replied to your review")
		c.Heading = en.t("Ulasan Anda dibalas", "Your review has a reply")
		c.Paragraphs = []string{d["reply"]}
		c.Action = viewBooking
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
<p style="margin:16px 0 0;font-size:14px;color:#57656a">{{.Help}}</p>
</td></tr></table></td></tr></table></body></html>`))

// text composes a stored event in the given language.
func text(n *models.Notification, en lang) (content, error) {
	data := map[string]string{}
	if n.Payload != "" {
		if err := json.Unmarshal([]byte(n.Payload), &data); err != nil {
			return content{}, fmt.Errorf("decode notification payload: %w", err)
		}
	}
	c, err := compose(n.Template, en, data)
	c.Details = slices.DeleteFunc(c.Details, func(d detail) bool { return d.Value == "" })
	if c.Action == "" {
		c.ActionURL = ""
	}
	return c, err
}

// RenderNotification turns a stored event into the message to deliver, in the
// recipient's language.
func RenderNotification(n models.Notification) (EmailMessage, error) {
	en := lang(n.Locale == "en")
	c, err := text(&n, en)
	if err != nil {
		return EmailMessage{}, err
	}
	if OptionalEmail(n.Type) != "" {
		c.Footnote = en.t("Anda bisa mematikan email ini di pengaturan akun Temu.in.", "You can turn this email off in your Temu.in account settings.")
	}
	greeting := en.t("Halo,", "Hello,")
	if n.RecipientName != "" {
		greeting = en.t("Halo ", "Hello ") + n.RecipientName + ","
	}

	help := en.t("Ada pertanyaan? Balas saja email ini.", "Any questions? Just reply to this email.")

	var html bytes.Buffer
	if err := layout.Execute(&html, struct {
		Lang, Greeting, Help string
		C                    content
	}{en.t("id", "en"), greeting, help, c}); err != nil {
		return EmailMessage{}, fmt.Errorf("render email: %w", err)
	}

	var plain strings.Builder
	fmt.Fprintf(&plain, "%s\n\n%s\n", c.Heading, greeting)
	for _, p := range c.Paragraphs {
		fmt.Fprintf(&plain, "\n%s\n", p)
	}
	if len(c.Details) > 0 {
		plain.WriteByte('\n')
		for _, d := range c.Details {
			fmt.Fprintf(&plain, "%s: %s\n", d.Label, d.Value)
		}
	}
	if c.ActionURL != "" {
		fmt.Fprintf(&plain, "\n%s:\n%s\n", c.Action, c.ActionURL)
	}
	if c.Footnote != "" {
		fmt.Fprintf(&plain, "\n%s\n", c.Footnote)
	}
	fmt.Fprintf(&plain, "\n%s\n", help)
	return EmailMessage{To: n.RecipientEmail, ToName: n.RecipientName, Subject: c.Subject, Text: plain.String(), HTML: html.String(), Attachments: appointmentFile(n, en)}, nil
}

// calendarFiles are the emails that carry the appointment for the reader's own
// calendar, with its state and whether they go to the provider.
var calendarFiles = map[string]struct {
	status      string
	forProvider bool
}{
	models.NotificationTypeBookingConfirmationCustomer: {status: ics.Confirmed},
	models.NotificationTypeBookingConfirmationProvider: {status: ics.Confirmed, forProvider: true},
	models.NotificationTypeBookingRescheduledCustomer:  {status: ics.Confirmed},
	models.NotificationTypeBookingRescheduledProvider:  {status: ics.Confirmed, forProvider: true},
	models.NotificationTypeBookingCancellationCustomer: {status: ics.Cancelled},
	models.NotificationTypeBookingCancellationProvider: {status: ics.Cancelled, forProvider: true},
}

// appointmentFile lets the reader add the appointment to a calendar, with those
// of the same series that changed along with it. A later version replaces an
// earlier one there.
func appointmentFile(n models.Notification, en lang) []Attachment {
	kind, ok := calendarFiles[n.Template]
	d := map[string]string{}
	if err := json.Unmarshal([]byte(n.Payload), &d); err != nil || !ok || d["times"] == "" {
		return nil
	}
	e := ics.Event{Updated: n.CreatedAt, Status: kind.status, Description: d["staff_name"]}
	base := strings.TrimSuffix(d["link"], d["booking_id"])
	if kind.forProvider {
		e.Summary = d["customer_name"] + ", " + d["service_name"]
	} else {
		e.Summary, e.Location = d["service_name"]+", "+d["business_name"], d["address"]
	}
	var events []ics.Event
	for one := range strings.SplitSeq(d["times"], ",") {
		var id, sequence uint
		var start, end int64
		if _, err := fmt.Sscanf(one, timesFormat, &id, &sequence, &start, &end); err != nil {
			return nil
		}
		e.UID, e.Sequence, e.Start, e.End, e.URL = ics.UID(id), int(sequence), time.Unix(start, 0), time.Unix(end, 0), base+strconv.FormatUint(uint64(id), 10)
		events = append(events, e)
	}
	return []Attachment{{Filename: en.t("janji-temu.ics", "appointment.ics"), ContentType: ics.ContentType, Content: ics.Calendar("", events...)}}
}

// Brief is a message as the app shows it.
type Brief struct {
	Title string
	Body  string
	// When is the appointment the message is about, in words.
	When string
	// Link is a path inside the web app, or "".
	Link string
}

// Summarize renders a stored event for the app, in the reader's language.
func Summarize(n *models.Notification, locale string) (Brief, error) {
	en := lang(locale == "en")
	c, err := text(n, en)
	if err != nil {
		return Brief{}, err
	}
	data := map[string]string{}
	_ = json.Unmarshal([]byte(n.Payload), &data) // text has decoded it already
	out := Brief{Title: c.Subject, Body: strings.Join(c.Paragraphs, " ")}
	if data["date"] != "" {
		out.When = fmt.Sprintf("%s, %s %s", en.date(data["date"]), data["start_time"], data["zone"])
	}
	if u, err := url.Parse(c.ActionURL); err == nil && c.ActionURL != "" {
		out.Link = u.RequestURI()
	}
	return out, nil
}
