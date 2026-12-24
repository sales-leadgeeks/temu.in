# Tindakan yang memerlukan manusia

Setiap entri memuat langkah, variabel yang harus diisi, dan perintah verifikasi.

## 1. Aktifkan GitHub Actions

Per 24 Desember 2026, API GitHub melaporkan nol workflow dan nol run untuk repo ini walaupun `.github/workflows/ci.yml` ada di `main`, jadi CI belum pernah memeriksa commit sesi ini. Pengaturannya tidak dapat dibaca atau diubah dari sesi ini.

1. Buka Settings → Actions → General dan pilih "Allow all actions and reusable workflows" (atau izinkan action yang dipakai di `ci.yml`).
2. Buka tab Actions dan jalankan ulang workflow CI, atau push satu commit.

Verifikasi:

```bash
gh run list --branch main --limit 1
```

## 2. Midtrans

1. Di dashboard Midtrans (mulai dari Sandbox), buka Settings → Access Keys. Salin **Server Key** dan **Signature Secret Key**. Keduanya berbeda.
2. Isi variabel: `MIDTRANS_BASE_URL` (`https://api.sandbox.midtrans.com` atau `https://api.midtrans.com`), `MIDTRANS_SERVER_KEY`, `MIDTRANS_SIGNATURE_KEY`.
3. Atur Notification URL ke `https://<domain>/api/payments/webhook`.
4. Aktifkan metode pembayaran yang diinginkan. Transfer bank dan gerai tidak bisa direfund lewat API, jadi refund-nya masuk antrean manual.

Verifikasi klien terhadap sandbox (membuat dan membatalkan satu transaksi Rp10.000):

```bash
cd backend && MIDTRANS_SANDBOX_SERVER_KEY=... go test ./internal/payment/ -run Sandbox -v
```

Lalu lakukan satu booking berbayar di staging dan pastikan statusnya menjadi "Dikonfirmasi". Hanya itu yang membuktikan Signature Secret Key dan Notification URL benar.

## 3. Email

Pilih satu penyedia. SendGrid: buat API key dengan izin Mail Send, verifikasi domain pengirim, lalu isi `EMAIL_PROVIDER=sendgrid`, `SENDGRID_API_KEY`, `EMAIL_FROM`. SMTP lain: `EMAIL_PROVIDER=smtp`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_TLS=starttls` atau `tls`.

Verifikasi SendGrid tanpa mengirim email sungguhan:

```bash
cd backend && SENDGRID_SANDBOX_API_KEY=... SENDGRID_SANDBOX_FROM_EMAIL=... SENDGRID_SANDBOX_TO_EMAIL=... go test ./internal/notification/ -run Sandbox -v
```
