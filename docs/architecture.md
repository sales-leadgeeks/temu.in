# Arsitektur

Satu monolit modular: API Go, aplikasi web React, PostgreSQL. Redis hanya menghitung rate limit.

```mermaid
flowchart LR
  browser[Browser] -->|HTTPS| web[Nginx<br>aplikasi web, TLS]
  other[Situs penyedia] -->|bingkai /embed| web
  web -->|/api| api1[API 1]
  web -->|/api| api2[API 2]
  api1 & api2 --> pg[(PostgreSQL)]
  api1 & api2 --> redis[(Redis<br>rate limit)]
  api1 & api2 --> s3[(S3<br>foto)]
  api1 & api2 --> midtrans[Midtrans]
  api1 & api2 --> mail[SendGrid / SMTP]
  api1 & api2 --> wa[WhatsApp Cloud API]
  midtrans -->|webhook| web
  backup[Backup] --> pg
  backup --> s3b[(S3 lain<br>terenkripsi)]
```

Setiap replika API sama: melayani HTTP dan menjalankan job. PostgreSQL yang membagi pekerjaan, jadi menambah replika selalu aman.

## Package backend

| Package | Tanggung jawab |
|---|---|
| `server`, `router`, `config` | proses, rute, dan pengaturan |
| `auth`, `account` | masuk, sesi, autentikator, Google, profil, ekspor dan hapus akun |
| `catalog`, `review` | pencarian, profil usaha, foto, favorit, ulasan |
| `availability`, `localtime` | slot kosong per orang dalam zona waktu usaha |
| `booking` | booking, hold, pindah jadwal, batal, daftar tunggu, booking berulang, aturan refund |
| `payment` | Midtrans, penyelesaian pembayaran, refund, rekonsiliasi |
| `promo`, `ledger` | kode promo; buku besar, saldo, dan pencairan |
| `notification`, `inbox` | outbox email dan WhatsApp, templat; pemberitahuan di aplikasi |
| `live` | ketersediaan langsung (SSE di atas `LISTEN/NOTIFY`) |
| `calendar`, `ics` | tautan kalender dan lampiran undangan |
| `admin`, `report`, `audit` | halaman admin, analitik, unduhan CSV, catatan tindakan |
| `storage`, `imaging`, `backup`, `secretbox` | S3, pengolahan foto, backup, enkripsi kolom |
| `telemetry`, `logging`, `health`, `ratelimit`, `middleware` | operasional |
| `testutil`, `testworld`, `fake*`, `authtest` | hanya untuk test dan pengembangan |

Setiap package memakai `handler → service → GORM`. Handler hanya membaca permintaan dan menulis jawaban. Kepemilikan usaha diperiksa di satu tempat, `auth.RequireProviderAccess`.

## Siklus booking

```mermaid
stateDiagram-v2
  [*] --> pending: berbayar, waktu ditahan 30 menit
  [*] --> confirmed: gratis atau walk-in
  pending --> confirmed: Midtrans menyatakan lunas
  pending --> expired: hold habis
  pending --> cancelled
  expired --> confirmed: uang datang terlambat, waktu masih kosong
  confirmed --> cancelled: refund sesuai aturan
  confirmed --> completed: oleh usaha, atau sehari setelah selesai
  confirmed --> no_show
```

- Constraint `EXCLUDE` PostgreSQL menolak dua booking yang menahan waktu orang yang sama, termasuk jedanya. Pemeriksaan di kode hanya memberi pesan yang lebih baik.
- Waktu dibebaskan lebih dulu, baru layanan luar dihubungi. Tidak ada transaksi database yang terbuka selama menunggu Midtrans.

## Uang

`payment.Service.Sync` satu-satunya jalan yang mengubah pembayaran. Webhook, halaman kembali, tombol bayar, akhir hold, dan rekonsiliasi semuanya membaca status dari API Midtrans, lalu menyelesaikan di satu transaksi: pembayaran, booking, refund, buku besar, dan email.

Urutan kunci baris selalu sama supaya tidak ada deadlock: **pelanggan → usaha → kode promo → booking (ID naik) → pembayaran → refund**.

Buku besar hanya ditambah. Setelah setiap perubahan, `ledger.Sync` menghitung berapa seharusnya hak usaha dari sebuah booking dan menulis selisihnya.

## Pekerjaan latar

Job berjalan di setiap replika dan mengambil baris dengan `FOR UPDATE SKIP LOCKED`. Pesan ditulis di transaksi yang sama dengan perubahannya, jadi tidak ada email tanpa booking dan tidak ada booking tanpa email.

| Job | Jeda | Tugas |
|---|---|---|
| `notifications`, `whatsapp` | 5 dan 10 detik | mengirim outbox |
| `expire-holds` | 15 detik | membebaskan waktu yang tidak dibayar |
| `refunds` | 15 detik | mengirim refund ke Midtrans |
| `reconcile-payments` | 30 detik | menanyakan pembayaran terbuka |
| `waitlist` | 30 detik | menawarkan waktu yang bebas |
| `reminders` | 1 menit | mengantrekan pengingat |
| `booking-housekeeping`, `session-housekeeping`, `reseal-secrets` | 10 menit sampai 6 jam | menutup booking lama, membersihkan sesi, menulis ulang rahasia dengan kunci baru |

## Keamanan

- Access token 15 menit di memori browser. Refresh token di cookie `HttpOnly; Secure; SameSite=Strict` untuk `/api/auth`, berputar setiap dipakai; pemakaian ulang mengakhiri sesinya.
- Token hanya memuat ID. Peran dan penangguhan dibaca dari database pada setiap permintaan.
- Token reset, verifikasi, dan kalender disimpan sebagai hash. Rahasia autentikator dan nomor rekening dienkripsi dengan `DATA_ENCRYPTION_KEY`.
- Di produksi admin wajib memakai autentikator.
- Role database aplikasi bukan superuser. Semua container tanpa root, tanpa capability, dan dengan sistem berkas hanya-baca.

Alasan setiap keputusan ada di [production/DECISIONS.md](production/DECISIONS.md).
