# Laporan progres Temu.in

Diperbarui 24 Desember 2026, setelah fase 0 sampai 3. Status per item dan buktinya ada di [production/STATE.md](production/STATE.md). Angka di bawah diukur di mesin pengembangan dengan 4 inti, bukan perkiraan.

## Yang sudah berjalan

Pelanggan, penyedia, dan admin bisa menyelesaikan seluruh alur utama lewat browser: mendaftar dan memverifikasi email, mencari penyedia, booking, membayar, membayar ulang, memindah jadwal, membatalkan dengan refund, memberi ulasan, mendaftarkan usaha, mengatur jam buka dan layanan, mencatat walk-in, menyetujui penyedia, menutup refund manual, dan mengekspor atau menghapus data akun.

## Hasil terukur

| Pemeriksaan | Hasil |
|---|---|
| `gofmt`, `go vet`, `go build` | lulus |
| `go test -race` dengan PostgreSQL nyata | lulus |
| Coverage | auth 85,0%, availability 83,4%, booking 83,8%, payment 83,7%; semua package lain di atas 60% (gerbang CI: 80% dan 60%) |
| `govulncheck` | 0 kerentanan yang terpanggil |
| `npm audit` (frontend dan e2e, termasuk dependency pengembangan) | 0 |
| Trivy pada repo | 0 HIGH/CRITICAL yang sudah ada perbaikannya |
| ESLint, tipe, dan pemeriksaan terjemahan | lulus, 779 teks dalam dua bahasa |
| Vitest | 37 test |
| Playwright desktop dan ponsel 360 px terhadap image produksi | 57 lulus, 0 gagal (222 detik) |
| axe WCAG 2.2 AA pada semua halaman, tema terang dan gelap | 0 pelanggaran serius |
| Lint OpenAPI dan uji kontrak | lulus |

## Yang belum terbukti

- **GitHub Actions belum pernah berjalan** untuk repo ini. Semua perintah CI dijalankan lokal. Lihat HUMAN-ACTIONS 1.
- **Midtrans, SendGrid, dan S3 yang sebenarnya belum pernah dipanggil.** Pengujian memakai Midtrans palsu, Mailpit, dan versitygw.
- Uji beban, Lighthouse, metrics, deployment produksi, dan backup belum dikerjakan (fase 5).
- Fitur lanjutan (fase 4) belum ada.

## Risiko terbuka

| Prioritas | Risiko | Rencana |
|---|---|---|
| P1 | Integrasi eksternal belum terbukti dengan kredensial nyata | HUMAN-ACTIONS 2 sampai 4 |
| P1 | Halaman hukum masih draf | HUMAN-ACTIONS 5 |
| P2 | Migrasi masih berjalan saat API dimulai | O2 |
| P2 | Belum ada metrics, alert, dan backup | O1, O4 |

## Menjalankan ulang pemeriksaan

```bash
./scripts/gate.sh
```

```bash
docker compose up -d --build && ./scripts/smoke.sh && ./scripts/gate.sh e2e
```
