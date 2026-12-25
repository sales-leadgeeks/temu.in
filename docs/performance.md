# Performa

Diukur 25 Desember 2026 di mesin pengembangan 4 inti. API, PostgreSQL, dan pembuat beban berbagi mesin yang sama; API dibatasi seperti satu replika produksi (1,5 vCPU, 512 MB).

## Beban

`scripts/load/data.sql` membuat 100.143 booking, 66.860 pembayaran, 300.429 pemberitahuan, 500 usaha, dan 20.000 pelanggan. Satu usaha punya 20 orang dan 20.000 booking; seperempat permintaan menuju ke sana. Campurannya meniru malam yang ramai: 70% mencari dan melihat jadwal, sisanya daftar pelanggan, usaha, dan admin. Semua hanya membaca.

```bash
RATE=100 DURATION=2m scripts/load/run.sh
```

| Permintaan | p95 pada 100/detik | p95 pada 300/detik |
|---|---:|---:|
| Jam kosong satu hari | 12 ms | 64 ms |
| Kalender sebulan | 21 ms | 69 ms |
| Pencarian penyedia | 21 ms | 84 ms |
| Halaman penyedia | 18 ms | 70 ms |
| Ulasan | 24 ms | 71 ms |
| Booking pelanggan | 22 ms | 83 ms |
| Booking usaha (dengan cari dan saring) | 45 ms | 150 ms |
| Saldo usaha | 84 ms | 276 ms |
| Daftar admin | 93 ms | **309 ms** |
| Daftar pelanggan usaha | 138 ms | **581 ms** |
| Ringkasan admin 90 hari | 150 ms | **647 ms** |
| Analitik usaha 90 hari | 265 ms | **1,26 detik** |

Pada 100/detik: 12.020 permintaan, 0 gagal, semua di bawah target 300 ms. Pada 300/detik tidak ada yang gagal dan semua halaman pelanggan tetap di bawah 85 ms, tetapi laporan berat melewati target. Satu server dengan dua replika karena itu cukup untuk sekitar 100 sampai 300 permintaan per detik; di atas itu laporan yang pertama kali perlu dipindah atau diringkas.

Yang tidak diukur: beban menulis yang tinggi (kebenaran booking bersamaan dibuktikan test, bukan kecepatannya) dan jaringan internet.

## Indeks

Setiap query utama memakai indeks pada data di atas. Yang diubah setelah `EXPLAIN` (migrasi 23):

- Jam kosong membaca seluruh riwayat setiap orang. Dengan batas bawah 36 jam: 9,2 ms menjadi 0,4 ms, dan tidak lagi tumbuh bersama riwayatnya.
- `bookings(created_at)` dan `payments(created_at)`: monitoring dan ringkasan admin sebelumnya membaca seluruh tabel.
- Tujuh indeks yang mengulang indeks lain atau tidak pernah dipakai dihapus.

## Lighthouse

Ponsel, jaringan 4G lambat dan CPU 4× lebih lambat yang disimulasikan, terhadap image dan pengaturan Nginx produksi (TLS, HTTP/2):

| Halaman | Performa | Aksesibilitas | Praktik terbaik | SEO |
|---|---:|---:|---:|---:|
| Beranda | 97 | 100 | 100 | 100 |
| Pencarian | 97 | 100 | 100 | 100 |
| Halaman penyedia | 97 | 100 | 100 | 100 |
| Untuk pemilik usaha | 98 | 100 | 100 | 100 |
| Ketentuan | 99 | 100 | 100 | 100 |
| Masuk | 97 | 100 | 100 | – |
| Daftar | 97 | 100 | 100 | – |
| Pemesanan | 93 | 100 | 100 | – |
| Widget | 97 | 100 | 100 | – |

Halaman yang bertanda – sengaja memakai `noindex`; Lighthouse menilainya 66 sampai 69 hanya karena itu. Terhadap stack pengembangan (HTTP/1.1, enam berkas sekaligus) performanya 3 sampai 5 poin lebih rendah.

Aplikasi awal 197 KB (gzip), hampir seluruhnya React, router, dan komponen menu. Setiap halaman dimuat terpisah; teks bahasa Indonesia dan data halaman penyedia diminta bersamaan dengan kodenya, bukan sesudahnya. Berkas dengan hash di namanya disimpan browser selama setahun, HTML selalu diperiksa ulang.
