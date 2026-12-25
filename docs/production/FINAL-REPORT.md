# Laporan akhir

25 Desember 2026, commit `1c753be` dan sesudahnya. Dimulai dari `6da3d15`. Status dan bukti setiap item ada di [STATE.md](STATE.md), alasan setiap keputusan di [DECISIONS.md](DECISIONS.md).

**Ringkasnya:** kodenya selesai dan lulus semua pemeriksaan di lingkungan pengembangan dan CI. **Belum pernah ada uang, email, atau foto sungguhan yang melewatinya, dan belum pernah ada server sungguhan yang menjalankannya.** Jangan membuka pendaftaran umum sebelum langkah 1 sampai 5 di bagian "Yang harus dilakukan manusia" selesai.

## Yang dibuat

- **Booking dan pembayaran.** Waktu ditahan 30 menit, constraint database menolak bentrok, satu jalur penyelesaian yang selalu membaca status dari API Midtrans, refund otomatis dan antrean manual, rekonsiliasi, bayar ulang, pindah jadwal, zona waktu per usaha.
- **Pelanggan.** Pencarian, halaman usaha, booking bertahap dengan pilihan orang, daftar tunggu, booking berulang, kode promo, ulasan, favorit, struk, kalender, pengingat email dan WhatsApp, aplikasi yang bisa dipasang dengan salinan offline.
- **Usaha.** Pendaftaran dan persetujuan, tim, layanan, jam buka, kalender, walk-in, pelanggan, analitik, ekspor CSV, saldo dan pencairan, widget untuk situs sendiri.
- **Admin.** Ringkasan, persetujuan, pengguna, booking, pembayaran, refund, pencairan, pesan, ulasan, kategori, kode promo, catatan audit.
- **Keamanan.** Sesi yang bisa dicabut, autentikator (wajib untuk admin di produksi), masuk dengan Google, rate limit, enkripsi rekening, ekspor dan hapus akun, konfigurasi yang menolak berjalan bila tidak aman.
- **Operasional.** Compose produksi dengan TLS, deploy dan rollback tanpa galat API, backup terenkripsi, metrics, 18 alert, dasbor, enam runbook, rilis dengan SBOM.

## Hasil terukur

| Pemeriksaan | Hasil |
|---|---|
| Gate lengkap dan test browser, tiga kali berturut-turut pada commit yang sama | lulus tiga kali, tanpa satu pun kegagalan |
| Backend | 352 test dengan `-race` dan PostgreSQL nyata |
| Coverage | auth 84,9%, availability 89,9%, booking 83,0%, payment 82,7%, promo 85,4%, ledger 81,7%; semua package lain di atas 60% (terendah 68%) |
| Frontend | 61 test Vitest |
| Browser | 91 lulus, 0 gagal, 1 dilewati (hanya berlaku untuk satu ukuran layar), desktop dan ponsel 360 px, image produksi |
| Aksesibilitas | axe WCAG 2.2 AA: 0 masalah serius di semua halaman, terang dan gelap; booking hanya dengan keyboard |
| Beban | 100.143 booking, satu replika (1,5 vCPU, 512 MB): pada 100 permintaan/detik semua p95 di bawah 300 ms, jam kosong 12 ms. Pada 300/detik halaman pelanggan di bawah 85 ms, tetapi laporan usaha dan admin sampai 1,3 detik |
| Lighthouse ponsel | performa 93–99, aksesibilitas 100, praktik terbaik 100, SEO 100 pada halaman yang boleh diindeks |
| Kerentanan | 0 HIGH/CRITICAL yang sudah ada perbaikannya (govulncheck, npm audit, Trivy pada repo dan image) |
| Latihan produksi | instalasi, restore, pembaruan dengan migrasi, versi rusak, rollback, ganti kata sandi: 0 galat API. Mengganti Nginx menutup pintu kurang dari sedetik |

Audit akhir juga mencakup: clone baru dengan hanya mengikuti README, 300 permintaan dengan orang yang salah, webhook palsu, harga dan peran yang diubah, token yang dipakai ulang, 50 booking serentak untuk satu waktu (1 berhasil, 49 ditolak, tanpa 500), dan teks jahat di setiap kolom. Empat review independen atas fase 4 dan 5 menemukan 57 masalah tambahan; semuanya diperbaiki, yang terberat adalah booking lunas yang batal karena pembayaran gandanya dikembalikan.

## Hanya diuji terhadap tiruan

| Layanan | Yang dipakai saat menguji | Yang belum terbukti |
|---|---|---|
| Midtrans | server palsu buatan sendiri menurut dokumentasi | bentuk jawaban dan webhook sungguhan, refund per metode bayar, Signature Key |
| SendGrid | server palsu; Mailpit lewat SMTP | pengiriman, reputasi domain, batas pengiriman |
| S3 | versitygw dan server palsu | penyedia Anda dan izin kuncinya |
| Google, WhatsApp | server palsu; dokumentasi resminya tidak bisa dibuka dari sini, isinya diperiksa lewat hasil pencarian | seluruhnya |
| Let's Encrypt | sertifikat sementara | penerbitan dan pembaruan sertifikat |
| ghcr.io | registry di dalam job CI | langkah menerbitkan |

## Yang tidak ada atau terbatas

- **Tidak ada item yang `blocked`.** Yang tersisa memerlukan akun, uang, atau orang.
- Halaman hukum masih draf dan menampilkannya.
- Satu server: bila hilang, pemulihannya instalasi baru dan restore, dan data paling banyak satu hari hilang. Pembayarannya bisa ditelusuri di Midtrans.
- Chargeback sebagian hanya dilaporkan di log, karena Midtrans tidak menyebut jumlahnya. Pencairan selalu ditransfer dengan tangan.
- Kode promo Temu.in tetap bisa disalahgunakan oleh usaha dan pelanggan palsu yang bekerja sama, sebatas jumlah maksimum kodenya.
- Kegagalan WhatsApp yang diketahui Meta belakangan tidak terlihat.
- Beban menulis yang tinggi dan data jauh di atas 100.000 booking tidak diukur. Browser selain Chromium, pembaca layar sungguhan, dan ponsel fisik tidak dicoba.
- Semua pengguna lama harus masuk ulang sekali. Kembali ke versi sebelum migrasi 7 tidak mungkin setelah dua orang dalam satu usaha punya janji temu bersamaan.

## Yang harus dilakukan manusia

Langkah, variabel, dan perintah verifikasinya ada di [HUMAN-ACTIONS.md](HUMAN-ACTIONS.md). Berurutan:

1. Tinjauan hukum dan pendaftaran PSE.
2. Akun Midtrans, email dengan alamat bantuan, dan bucket foto.
3. Lindungi `main`, lalu tag `v1.0.0` untuk rilis pertama.
4. Server uji dengan sandbox Midtrans: satu booking berbayar, satu refund, satu restore dengan kunci privat Anda.
5. Server produksi, dan satu booking kecil dengan uang sungguhan.
6. Pemantau dari luar, alert uji, dan jadwal latihan restore.
7. Opsional: Google, WhatsApp, Sentry.

## Yang perlu diketahui pemilik repo

- Frontend lama diganti seluruhnya. Berkas yang dihapus: `docs/project-checklist-and-sprints.md`, `.omo/`, `.trivyignore`, `nginx/`, `frontend/nginx.conf`, tiga berkas contoh environment lama, konfigurasi hasil kompilasi, dan endpoint yang tidak dipakai lagi (`create-intent`, `confirm`).
- `docs/AGENT.md` tetap spesifikasi awal, bukan gambaran kode sekarang. Mulailah dari [architecture.md](../architecture.md).
- `graphify` tidak terpasang di lingkungan ini, jadi `graphify-out/` tidak diperbarui.
