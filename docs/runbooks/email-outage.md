# Email atau WhatsApp tidak terkirim

Alert: `MessagesStuck`, `MessagesGivenUp`.

Setiap pesan disimpan di database bersama perubahan yang memicunya, dan dicoba delapan kali dengan jeda yang makin panjang. Booking dan pembayaran tidak bergantung pada email. Yang terhambat: pendaftaran (tautan verifikasi) dan lupa kata sandi.

## 1. Alasannya

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "SELECT channel, status, count(*), min(created_at) AS tertua, max(left(last_error, 120)) AS galat FROM notifications WHERE status IN ('pending', 'retry', 'processing', 'dead_letter') GROUP BY 1, 2"
```

- `401`/`403` dari SendGrid: API key dicabut, atau akun ditangguhkan.
- Alamat pengirim ditolak: verifikasi domain (SPF, DKIM) hilang.
- Timeout: gangguan di penyedia, atau server memblokir port 587.

## 2. Pindah penyedia

Isi `EMAIL_PROVIDER=smtp` dan `SMTP_*` dengan akun cadangan di `deploy/.env`, lalu:

```bash
deploy/temu deploy
```

## 3. Kirim ulang yang sudah menyerah

Satu per satu di **Admin → Pesan**, atau semuanya dari sehari terakhir. Jangan mengirim pengingat yang sudah basi; aplikasi melewatinya sendiri.

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "UPDATE notifications SET status = 'pending', attempts = 0, next_attempt_at = now(), locked_at = NULL WHERE status = 'dead_letter' AND channel = 'email' AND created_at > now() - interval '1 day'"
```

## WhatsApp

Token Meta kedaluwarsa bila bukan token System User. Bila gangguannya lama, kosongkan `WHATSAPP_ACCESS_TOKEN` dan `WHATSAPP_PHONE_NUMBER_ID`, lalu `deploy/temu deploy`: pengingat tetap dikirim lewat email.
