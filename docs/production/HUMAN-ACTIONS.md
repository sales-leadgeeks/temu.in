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

## 4. Penyimpanan foto

Buat satu bucket privat pada layanan S3 mana pun (AWS S3, Cloudflare R2, MinIO) dan satu kunci akses yang hanya boleh membaca, menulis, dan menghapus objek di bucket itu. Isi `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`.

Verifikasi (menulis, membaca, dan menghapus satu objek uji):

```bash
cd backend && TEST_S3_ENDPOINT=... TEST_S3_REGION=... TEST_S3_BUCKET=... TEST_S3_ACCESS_KEY=... TEST_S3_SECRET_KEY=... go test ./internal/storage/ -v
```

## 5. Tinjauan hukum

Halaman `/privacy`, `/terms`, dan `/refunds` adalah **draf** yang menggambarkan perilaku aplikasi, bukan nasihat hukum. Semua halaman menampilkan tanda draf.

1. Minta penasihat hukum meninjau ketiga halaman, terutama UU 27/2022 (Pelindungan Data Pribadi), UU 8/1999 (Perlindungan Konsumen), dan PP 80/2019 (Perdagangan Melalui Sistem Elektronik).
2. Lengkapi nama badan usaha, alamat, dan kontak pengaduan di `frontend/src/locales/id.json` dan `en.json` (kunci `legal`).
3. Pastikan pendaftaran PSE Lingkup Privat di Komdigi sudah selesai sebelum peluncuran.
4. Hapus tanda draf setelah disetujui.

Verifikasi:

```bash
grep -n '"draft' frontend/src/locales/id.json
```

## 6. Akun yang memiliki dua profil usaha

Aplikasi baru menganggap satu akun memiliki satu usaha. Bila ada data lama, jalankan kueri berikut di produksi sebelum rilis dan putuskan profil mana yang dipertahankan:

```sql
SELECT user_id, count(*) FROM service_providers WHERE deleted_at IS NULL GROUP BY user_id HAVING count(*) > 1;
```

