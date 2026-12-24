# Temu.in

Platform pemesanan janji temu dengan SPA React/TypeScript dan API Go/Gin. PostgreSQL menyimpan data utama, Redis menangani rate limit dan refresh-token state, sementara Nginx menjadi reverse proxy.

## Mulai cepat

Hanya perlu Docker:

```bash
docker compose up -d --build
```

Buka <http://localhost:5173> dan masuk dengan salah satu akun berikut. Semua memakai kata sandi `kata-sandi-lokal`.

| Akun | Peran |
|---|---|
| `admin@temu.test` | admin |
| `budi@temu.test`, `dewi@temu.test` | pelanggan |
| `sari@temu.test`, `andi@temu.test`, `rina@temu.test` | pemilik provider di Jakarta, Makassar, dan Jayapura |

| Alamat | Isi |
|---|---|
| <http://localhost:5173> | aplikasi web (meneruskan `/api` ke backend) |
| <http://localhost:8080/api> | API langsung |
| <http://localhost:8025> | Mailpit: semua email yang dikirim aplikasi |
| <http://localhost:8090> | Midtrans palsu, termasuk halaman pembayaran |

Verifikasi bahwa seluruh alur booking berbayar bekerja:

```bash
./scripts/smoke.sh
```

Data contoh dimuat oleh `cmd/seed`, aman dijalankan berulang, dan menolak berjalan bila `APP_ENV` bukan lingkungan pengembangan. Mulai dari awal dengan `docker compose down -v`.

Status pekerjaan ada di [docs/production/STATE.md](docs/production/STATE.md).

## Struktur

```text
backend/             API Go, migrasi, dan business logic
frontend/            SPA React, test Vitest, dan Nginx image
docs/                laporan progres, spesifikasi, dan dokumen produksi
scripts/             gate lokal, smoke test, dan alat bantu
docker-compose.yml   stack pengembangan
```

Readiness (`/api/health/ready`) mem-ping PostgreSQL (kritis, 503 bila gagal) dan Redis (non-kritis, 200 `degraded`).

Seluruh API memakai prefix `/api`.

## Kontrak booking, payment, dan otorisasi

`POST /api/bookings` memerlukan JWT dan body berikut:

```json
{
  "providerId": "provider-uuid",
  "serviceId": "service-uuid",
  "customerName": "Nama pelanggan",
  "slot": {
    "date": "2026-08-10",
    "start_time": "10:00",
    "end_time": "10:45"
  }
}
```

Backend memvalidasi bahwa service aktif dan dimiliki provider yang dipilih, memastikan durasi slot sama dengan durasi service, lalu mengambil harga dan currency dari katalog server. Klien tidak dapat menetapkan harga sendiri. Endpoint availability publik juga memerlukan `serviceId` agar slot dihitung memakai durasi service, bukan interval tetap 30 menit.

`POST /api/payments/create-intent` dan `/api/payments/confirm` hanya dapat dipanggil user terautentikasi. Keduanya menggunakan provider Midtrans melalui interface provider; `POST /api/payments/webhook` adalah endpoint publik yang memverifikasi signature SHA-512, mencocokkan nominal, mengabaikan transisi status yang mundur, dan mencatat digest webhook untuk idempotency. Booking baru menjadi confirmed setelah payment succeeded, dan `payment_status` diperbarui bersama status booking.

Customer hanya dapat melihat atau membatalkan booking miliknya. Provider atau admin diperlukan untuk mengelola provider, service, schedule, exception, statistik, serta confirm/complete booking; semua tindakan provider di-scope dengan provider ID.

## Pengembangan tanpa membangun ulang image

Jalankan layanan pendukung dengan Docker, lalu API dan frontend langsung di mesin Anda:

```bash
docker compose up -d postgres redis mailpit seed
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env
```

```bash
cd backend && go run ./cmd/fakemidtrans
```

```bash
cd backend && go run ./cmd/api
```

```bash
cd frontend && npm ci && npm run dev
```

Semua variabel dijelaskan di `backend/.env.example` dan `frontend/.env.example`.

## Integrasi eksternal

Midtrans dan SendGrid dipilih lewat environment. Langkah untuk memakai layanan sebenarnya ada di [docs/production/HUMAN-ACTIONS.md](docs/production/HUMAN-ACTIONS.md).

## Migrasi

API menjalankan migrasi otomatis saat startup. Migrasi juga dapat dijalankan terpisah:

```bash
cd backend
go run ./cmd/migrate
```

Migrasi mencakup constraint database yang menolak booking provider dengan waktu tumpang tindih.

## QA

Gate lengkap, sama dengan CI (membutuhkan PostgreSQL dengan role yang boleh `CREATE DATABASE`):

```bash
./scripts/gate.sh
```

Atau sebagian: `./scripts/gate.sh backend`, `./scripts/gate.sh frontend`, `./scripts/gate.sh spec`.
