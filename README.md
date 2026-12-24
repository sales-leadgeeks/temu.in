# Temu.in

Platform pemesanan janji temu dengan SPA React/TypeScript dan API Go/Gin. PostgreSQL menyimpan semua data, termasuk sesi dan antrean pekerjaan latar. Redis hanya menghitung rate limit, penyimpanan S3 menyimpan foto, dan Nginx menyajikan aplikasi web serta meneruskan `/api`.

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
| <http://localhost:8080/api> | API langsung, spesifikasinya di `/api/openapi.yaml` |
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
e2e/                 test browser Playwright terhadap stack yang berjalan
docs/                laporan progres, spesifikasi, dan dokumen produksi
scripts/             gate lokal, smoke test, dan alat bantu
docker-compose.yml   stack pengembangan
```

Readiness (`/api/health/ready`) mem-ping PostgreSQL (kritis, 503 bila gagal) dan Redis (non-kritis, 200 `degraded`).

Seluruh API memakai prefix `/api`.

## Aturan inti

- **Harga dan durasi selalu dari server.** Klien hanya mengirim layanan dan waktu; `Idempotency-Key` membuat pengiriman ulang aman.
- **Slot ditahan 30 menit** selama booking belum dibayar, dan transaksi Midtrans berakhir pada saat yang sama. Constraint PostgreSQL menolak dua booking aktif yang tumpang tindih.
- **Status pembayaran hanya dari Midtrans.** Webhook, halaman kembali, tombol bayar, dan job rekonsiliasi memakai satu jalur yang membaca status API Midtrans.
- **Uang yang tidak bisa dipakai selalu dikembalikan**, lewat API bila metode bayarnya mendukung, atau lewat antrean manual admin.
- **Semua tanggal dan jam memakai zona waktu penyedia** (WIB, WITA, atau WIT).
- **Hanya penyedia yang disetujui admin** yang terlihat dan bisa dibooking. Pemilik hanya bisa mengelola usahanya sendiri.

Alasan di balik keputusan ini ada di [docs/production/DECISIONS.md](docs/production/DECISIONS.md).

## Pengembangan tanpa membangun ulang image

Jalankan layanan pendukung dengan Docker, lalu API dan frontend langsung di mesin Anda:

```bash
docker compose up -d postgres redis mailpit storage seed
cp backend/.env.example backend/.env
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

Vite meneruskan `/api` ke `http://localhost:8080` (ubah dengan `VITE_API_PROXY`). Semua variabel backend dijelaskan di `backend/.env.example`. Setelah mengubah `backend/openapi/openapi.yaml`, jalankan `npm run gen:api` dan commit `src/api/schema.ts`.

## Integrasi eksternal

Midtrans, SendGrid, dan penyimpanan S3 dipilih lewat environment. Langkah untuk memakai layanan sebenarnya ada di [docs/production/HUMAN-ACTIONS.md](docs/production/HUMAN-ACTIONS.md).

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

Test browser berjalan terhadap stack Compose yang sedang hidup, pada ukuran desktop dan ponsel 360 piksel:

```bash
cd e2e && npm ci && npx playwright install chromium && npm test
```
