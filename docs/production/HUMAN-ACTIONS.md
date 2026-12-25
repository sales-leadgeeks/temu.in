# Tindakan yang memerlukan manusia

Setiap entri memuat langkah, variabel yang harus diisi, dan perintah verifikasi.

## Urutan sebelum peluncuran

1. Tinjauan hukum dimulai lebih dulu, karena paling lama: bagian 5, termasuk pendaftaran PSE.
2. Akun: Midtrans (2), email dan alamat bantuan (3), bucket foto (4). Google (7) dan WhatsApp (8) opsional dan bisa menyusul.
3. Lindungi `main` (1), lalu buat rilis pertama (10).
4. Server uji: pasang dengan sandbox Midtrans dan `APP_ENV=staging` (11). Lakukan satu booking berbayar, satu refund, dan satu restore dengan kunci privat Anda.
5. Server produksi (11), dengan kunci produksi Midtrans. Ulangi satu booking berbayar kecil dengan uang sungguhan, lalu batalkan.
6. Pemantau dari luar dan jadwal latihan restore (12).

## 1. Lindungi branch `main`

GitHub Actions sudah berjalan. Agar kode yang gagal pemeriksaan tidak bisa masuk, buka Settings → Rules → Rulesets, buat aturan untuk `main`, dan wajibkan status check `backend`, `frontend`, `openapi`, `stack`, `production`, serta semua job `security`.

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

Isi juga `SUPPORT_EMAIL` dengan kotak surat yang benar-benar dibaca: alamat itu tampil di aplikasi, dan balasan semua email kita masuk ke sana. Pasang SPF, DKIM, dan DMARC untuk domain pengirim, kalau tidak emailnya masuk spam.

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
2. Lengkapi nama badan usaha dan alamatnya di `frontend/src/locales/id.json` dan `en.json` (kunci `legal`). Alamat pengaduan diambil dari `SUPPORT_EMAIL`. Sebutkan nama pemroses data yang benar-benar dipakai (penyedia email, S3, server, Sentry).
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


## 7. Masuk dengan Google (opsional)

Tanpa langkah ini tombol Google tidak tampil dan semuanya tetap berfungsi. Kodenya baru diuji terhadap server tiruan (`backend/internal/fakegoogle`), belum terhadap Google. Panduan resminya di <https://developers.google.com/identity/openid-connect/openid-connect> tidak bisa dibuka dari lingkungan pengembangan ini; baca sekali sebelum mengaktifkannya, juga aturan tampilan tombol di <https://developers.google.com/identity/branding-guidelines>.

1. Buat proyek di Google Cloud Console, isi layar persetujuan OAuth (nama, logo, tautan ke `/privacy` dan `/terms`), dan terbitkan.
2. Buat kredensial **OAuth client ID** jenis *Web application* dengan *Authorized redirect URI* persis `https://DOMAIN-ANDA/api/auth/google/callback`.
3. Isi `GOOGLE_CLIENT_ID` dan `GOOGLE_CLIENT_SECRET`, lalu mulai ulang backend. Jangan isi `GOOGLE_AUTH_URL` dan `GOOGLE_TOKEN_URL`.

Verifikasi: jawaban perintah ini memuat `"google_sign_in":true`, lalu masuk sekali dengan akun Gmail.

```bash
curl -s https://DOMAIN-ANDA/api/features
```

## 8. Pengingat WhatsApp (opsional)

Mati sampai langkah ini selesai. Kodenya mengikuti WhatsApp Cloud API dari Meta (Graph API v26.0) dan baru diuji terhadap server tiruan, belum terhadap Meta. Dokumentasi Meta tidak bisa dibuka dari lingkungan pengembangan ini; isinya diperiksa lewat hasil pencarian, jadi cocokkan sekali dengan <https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/overview>. Setiap pesan yang terkirim ditagih oleh Meta.

1. Buat akun Meta Business yang terverifikasi, aplikasi jenis *Business* dengan produk WhatsApp, dan daftarkan satu nomor telepon khusus.
2. Ajukan template bernama `temu_in_pengingat_janji`, kategori **Utility**, variabel **bernama** (`named`), dalam dua bahasa:
   - Indonesia (`id`): `Pengingat: janji temu {{service}} di {{business}} pada {{when}}. Lihat atau ubah janji temu Anda di aplikasi Temu.in. Pengingat WhatsApp bisa dimatikan di pengaturan akun.`
   - Inggris (`en`): `Reminder: your appointment for {{service}} at {{business}} is on {{when}}. See or change it in the Temu.in app. WhatsApp reminders can be switched off in your account settings.`
3. Setelah disetujui, buat *System User* dengan token permanen yang hanya punya izin `whatsapp_business_messaging`. Isi `WHATSAPP_ACCESS_TOKEN` dan `WHATSAPP_PHONE_NUMBER_ID`, lalu mulai ulang backend.
4. Sebutkan WhatsApp (Meta) sebagai pemroses data di kebijakan privasi saat tinjauan hukum.

Kegagalan pengiriman yang baru diketahui Meta belakangan dilaporkan lewat webhook, yang belum dibuat: status "terkirim" di halaman admin berarti diterima oleh Meta.

Verifikasi: kirim satu template ke nomor Anda sendiri dan pastikan jawabannya memuat `messages`.

```bash
curl -s "https://graph.facebook.com/v26.0/$WHATSAPP_PHONE_NUMBER_ID/messages" -H "Authorization: Bearer $WHATSAPP_ACCESS_TOKEN" -H "Content-Type: application/json" -d '{"messaging_product":"whatsapp","to":"62812XXXXXXXX","type":"template","template":{"name":"temu_in_pengingat_janji","language":{"code":"id"},"components":[{"type":"body","parameters":[{"type":"text","parameter_name":"service","text":"Uji coba"},{"type":"text","parameter_name":"business","text":"Temu.in"},{"type":"text","parameter_name":"when","text":"besok pukul 10:00 WIB"}]}]}}'
```

## 9. Uang yang sudah ditransfer sebelum ada buku besar

Hanya bila aplikasi pernah berjalan dengan pembayaran sungguhan sebelum migrasi 22. Buku besar dimulai dengan semua pembayaran yang pernah masuk, jadi uang yang dulu sudah ditransfer dengan tangan akan tampak masih harus dicairkan. Catat setiap transfer lama sebelum pencairan pertama:

```sql
BEGIN;
WITH p AS (
  INSERT INTO payouts (provider_id, amount, status, bank_name, account_holder, last4, closed_at, note)
  VALUES ('ID-USAHA', 1500000, 'paid', 'BCA', 'NAMA', '7890', NOW(), 'transfer lama, 2026-10-01') RETURNING id, provider_id, amount)
INSERT INTO ledger_entries (provider_id, payout_id, kind, amount) SELECT provider_id, id, 'payout', -amount FROM p;
COMMIT;
```

Verifikasi: saldo di halaman **Admin → Pencairan** sama dengan catatan Anda.

## 10. Rilis pertama

1. Buat tag di `main`:

```bash
git tag -a v1.0.0 -m "v1.0.0" && git push origin v1.0.0
```

2. Tunggu workflow **Release** selesai. Langkah menerbitkan ke ghcr.io belum pernah dijalankan; sisanya sudah dicoba tanpa menerbitkan.
3. Paket baru di ghcr.io privat. Jadikan publik di pengaturan paketnya, atau buat token `read:packages` untuk server.

Verifikasi:

```bash
docker buildx imagetools inspect ghcr.io/sales-leadgeeks/temu.in/backend:v1.0.0
```

## 11. Server

Ikuti [docs/deployment.md](../deployment.md). Yang harus disiapkan: server Linux x86-64 (2 vCPU, 4 GB), domain dengan catatan DNS untuk `DOMAIN` dan `www.DOMAIN`, bucket kedua di perusahaan lain untuk backup, dan akun email terpisah untuk alert (`ALERT_*`).

Simpan di pengelola kata sandi, bukan hanya di server: salinan `deploy/.env` (terutama `DATA_ENCRYPTION_KEY`) dan kunci privat backup. Tanpa keduanya data tidak bisa dipulihkan.

Buat dua akun admin, supaya kehilangan satu ponsel tidak mengunci semua orang.

Verifikasi:

```bash
deploy/temu status
```

## 12. Setelah peluncuran

- Pemantau dari luar untuk `https://DOMAIN/api/health/ready`, karena server yang mati tidak bisa mengirim alert sendiri.
- Kirim satu alert uji dan pastikan emailnya sampai:

```bash
deploy/temu compose exec alertmanager amtool alert add Uji severity=page --annotation=summary="Uji alert" --alertmanager.url=http://localhost:9093
```

- Setiap tiga bulan: latihan restore dengan kunci privat Anda ([runbook](../runbooks/database-restore.md), bagian Latihan).
- Setiap minggu: baca hasil workflow **Security** dan gabungkan pull request Dependabot yang hijau.
