# Temu.in

Platform pemesanan janji temu dengan SPA React/TypeScript dan API Go/Gin. PostgreSQL menyimpan semua data, termasuk sesi dan antrean pekerjaan latar. Redis hanya menghitung rate limit, penyimpanan S3 menyimpan foto, dan Nginx menyajikan aplikasi web serta meneruskan `/api`.

[![Rekaman layar: jam kosong di halaman depan diambil, datanya diperiksa, lalu booking dicap "Tercatat" dan salinan untuk usaha keluar dari belakangnya](docs/preview/temu.gif)](docs/preview/temu.mp4)

Dari jam kosong di halaman depan sampai booking tercatat. [Video yang lebih tajam (MP4, 12 detik)](docs/preview/temu.mp4).

## Tampilan

Semua gambar memakai data contoh.

**Halaman depan**, dalam tema terang dan gelap:

<p>
  <img src="docs/preview/depan-terang.webp" width="49%" alt="Halaman depan: pencarian dan kartu jam kosong berikutnya dengan jam weker di sudutnya">
  <img src="docs/preview/depan-gelap.webp" width="49%" alt="Halaman depan yang sama dalam tema gelap">
</p>

**Untuk pemilik usaha**, janji temu hari ini dan kalender mingguan:

<p>
  <img src="docs/preview/usaha-hari-ini.webp" width="49%" alt="Daftar janji temu hari ini dengan garis waktu sekarang">
  <img src="docs/preview/usaha-kalender.webp" width="49%" alt="Kalender mingguan dengan janji temu per hari">
</p>

**Di ponsel**, dari halaman depan ke halaman usaha dan booking yang sudah lunas, lalu hari ini untuk pemilik usaha:

<p>
  <img src="docs/preview/ponsel-depan.webp" width="23%" alt="Halaman depan di ponsel">
  <img src="docs/preview/ponsel-usaha.webp" width="23%" alt="Halaman Salon Melati di ponsel: layanan, durasi, dan harga">
  <img src="docs/preview/ponsel-booking.webp" width="23%" alt="Booking yang sudah lunas di ponsel, dengan nomor dan cap">
  <img src="docs/preview/ponsel-hari-ini.webp" width="23%" alt="Janji temu hari ini di ponsel pemilik usaha">
</p>

Arah desain, warna, dan gerakannya dijelaskan di [DESIGN.md](DESIGN.md).

## Mulai cepat

Hanya perlu Docker:

```bash
docker compose up -d --build
```

Bila PostgreSQL atau Redis sudah berjalan di mesin Anda, pilih port lain: `POSTGRES_PORT=55432 REDIS_PORT=56379 docker compose up -d --build`.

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

## Struktur

```text
backend/             API Go, migrasi, dan business logic
frontend/            SPA React, test Vitest, dan Nginx image
e2e/                 test browser Playwright terhadap stack yang berjalan
deploy/              produksi: Compose, skrip deploy, monitoring, dan latihannya
docs/                arsitektur, panduan, runbook, dan catatan keputusan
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

## Pengembangan tanpa membangun ulang image

Jalankan layanan pendukung dengan Docker, lalu API dan frontend langsung di mesin Anda:

```bash
docker compose up -d postgres redis mailpit storage seed
cp backend/.env.example backend/.env
```

```bash
cd backend && go run ./cmd/fakes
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

Dalam pengembangan API menjalankan migrasi saat dimulai. Di produksi `deploy/temu deploy` menjalankannya satu kali sebelum versi baru, dan API menolak berjalan pada skema yang tertinggal. Menjalankan sendiri:

```bash
cd backend && go run ./cmd/migrate
```

## Produksi

Satu server dengan Docker Compose, TLS, dua replika API, backup terenkripsi, dan monitoring. Lihat [docs/deployment.md](docs/deployment.md). Latihan lengkap di mesin sendiri, dari instalasi sampai rollback dan restore (sekitar tiga menit, tidak meninggalkan apa pun):

```bash
deploy/rehearse.sh
```

## Dokumentasi

| Halaman | Isi |
|---|---|
| [docs/architecture.md](docs/architecture.md) | susunan sistem, siklus booking dan uang |
| [docs/api.md](docs/api.md) | aturan umum API; spesifikasinya di `backend/openapi/openapi.yaml` |
| [docs/configuration.md](docs/configuration.md) | semua variabel lingkungan |
| [docs/deployment.md](docs/deployment.md) | memasang, memperbarui, backup, monitoring |
| [docs/performance.md](docs/performance.md) | uji beban, indeks, dan Lighthouse |
| [docs/runbooks/](docs/runbooks/README.md) | tindakan saat gangguan |
| [docs/production/DECISIONS.md](docs/production/DECISIONS.md) | keputusan dan alasannya |
| [docs/production/HUMAN-ACTIONS.md](docs/production/HUMAN-ACTIONS.md) | yang harus dilakukan manusia sebelum peluncuran |
| [docs/progress-report.md](docs/progress-report.md) | hasil terukur dan yang belum terbukti |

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
