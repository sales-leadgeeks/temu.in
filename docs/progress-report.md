# Laporan progres Temu.in

Diperbarui 25 Desember 2026, setelah fase 0 sampai 5. Status per item dan buktinya ada di [production/STATE.md](production/STATE.md). Angka di bawah diukur di mesin pengembangan dengan 4 inti, bukan perkiraan.

## Yang sudah berjalan

Pelanggan, penyedia, dan admin bisa menyelesaikan seluruh alur lewat browser, dalam bahasa Indonesia dan Inggris, di ponsel dan desktop: mendaftar (email atau Google), mencari, booking dengan pilihan orang, kode promo, dan booking berulang, membayar, membayar ulang, memindah jadwal, membatalkan dengan refund, daftar tunggu, ulasan, kalender; mendaftarkan usaha, tim, layanan, jam buka, walk-in, promo, saldo dan pencairan, widget; menyetujui penyedia, refund dan pencairan manual, analitik, dan catatan audit.

Produksi: satu server dengan TLS, dua replika API, backup terenkripsi, monitoring, dan skrip deploy dengan rollback, seluruhnya dilatih dari nol oleh CI.

## Hasil terukur

| Pemeriksaan | Hasil |
|---|---|
| `go test -race` dengan PostgreSQL nyata | lulus, 352 test |
| Coverage backend | auth 84,9%, availability 89,9%, booking 83,0%, payment 82,7%, promo 85,4%, ledger 81,7%; semua package lain di atas 60% (terendah 68%) |
| Vitest | 61 test lulus |
| Playwright, desktop dan ponsel 360 px, terhadap image produksi | 91 lulus, 0 gagal (sekitar 370 detik), tiga kali berturut-turut |
| axe WCAG 2.2 AA pada semua halaman, tema terang dan gelap | 0 pelanggaran serius |
| `govulncheck`, `npm audit`, Trivy (repo dan tiga image) | 0 kerentanan HIGH/CRITICAL yang sudah ada perbaikannya |
| Lint OpenAPI dan uji kontrak | lulus, 148 operasi |
| Beban, 100.143 booking, 100 permintaan/detik, satu replika | semua p95 di bawah 300 ms (jam kosong 12 ms) |
| Lighthouse ponsel, halaman publik | performa 93–99, aksesibilitas 100, praktik terbaik 100, SEO 100 |
| Latihan produksi (`deploy/rehearse.sh`) | instalasi, restore, pembaruan, versi rusak, rollback: 0 galat API |
| GitHub Actions pada `main` | semua job hijau pada `0f6f0d1` |

Rincian beban dan Lighthouse: [performance.md](performance.md).

## Yang belum terbukti

- **Midtrans, SendGrid, S3, Google, dan WhatsApp yang sebenarnya belum pernah dipanggil.** Semuanya diuji terhadap server palsu, Mailpit, dan versitygw.
- Let's Encrypt, server dengan IP publik, dan penerbitan image ke ghcr.io belum pernah dijalankan.
- Pembaca layar sungguhan dan perangkat fisik belum dicoba; hanya axe, keyboard, dan Chromium.

## Risiko terbuka

| Prioritas | Risiko | Rencana |
|---|---|---|
| P1 | Integrasi eksternal belum terbukti dengan kredensial nyata | HUMAN-ACTIONS 2 sampai 4 |
| P1 | Halaman hukum masih draf | HUMAN-ACTIONS 5 |
| P2 | Satu server: bila mati, pemulihannya instalasi baru dan restore, data paling banyak sehari hilang | deployment.md |
| P2 | Usaha dan pelanggan palsu bisa bekerja sama memakai kode promo Temu.in, sebatas jumlah maksimum kodenya | periksa sebelum mencairkan |

## Menjalankan ulang pemeriksaan

```bash
./scripts/gate.sh
```

```bash
docker compose up -d --build && ./scripts/smoke.sh && ./scripts/gate.sh e2e
```

```bash
deploy/rehearse.sh
```
