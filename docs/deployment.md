# Memasang Temu.in di server

Satu server Linux dengan Docker Compose. `deploy/temu` menjalankan semua langkah; `deploy/compose.yaml` memuat semua container. CI memasang seluruhnya dari nol pada setiap perubahan lewat `deploy/rehearse.sh`: instalasi, TLS, backup dan restore, pembaruan sambil melayani pengunjung, versi rusak, dan kembali ke versi lama.

## Yang dibutuhkan

- Server x86-64 dengan 2 vCPU, RAM 4 GB, dan disk 40 GB (tanpa monitoring cukup 2 GB). Ubuntu 24.04 atau Debian 13.
- Docker Engine 28 atau lebih baru dengan plugin Compose, `git`, `curl`, dan `openssl`.
- Domain dengan catatan A (dan AAAA bila server punya IPv6) untuk `DOMAIN` dan `www.DOMAIN`.
- Firewall yang hanya membuka port 22, 80, dan 443. Docker melewati aturan `ufw`, jadi atur di panel penyedia server juga. Compose tidak membuka port database, Redis, atau metrics.
- Akun Midtrans, email, dan S3: lihat [HUMAN-ACTIONS](production/HUMAN-ACTIONS.md).

## Instalasi pertama

```bash
git clone https://github.com/sales-leadgeeks/temu.in.git /opt/temu.in && cd /opt/temu.in
```

```bash
git checkout v1.0.0
```

Image di ghcr.io mungkin privat. Bila begitu, masuk sekali dengan token yang hanya boleh `read:packages`:

```bash
docker login ghcr.io
```

Buat `deploy/.env`. Semua rahasia internal diisi acak; baris lain harus Anda isi:

```bash
deploy/temu init temu.in
```

Buat pasangan kunci backup. Taruh kunci publik di `BACKUP_RECIPIENT`. Simpan kunci privat di pengelola kata sandi dan di kertas, **bukan di server**: tanpa kunci itu tidak ada backup yang bisa dibaca.

```bash
deploy/temu keygen v1.0.0
```

Isi `deploy/.env`, lalu pasang. Bila ada pengaturan yang kosong atau tidak aman, semuanya disebut sekaligus dan tidak ada yang dijalankan.

```bash
deploy/temu deploy v1.0.0
```

Situs sekarang memakai sertifikat sementara. Setelah DNS mengarah ke server, minta sertifikat yang sebenarnya. Selanjutnya sertifikat diperbarui sendiri.

```bash
deploy/temu certificate
```

Masuk sebagai admin dengan `ADMIN_EMAIL` dan pasang autentikator (wajib di produksi). Setelah itu ubah `ADMIN_SEED=false`, hapus `ADMIN_PASSWORD`, dan terapkan:

```bash
deploy/temu deploy
```

Periksa:

```bash
deploy/temu status
```

## Memperbarui

```bash
cd /opt/temu.in && git fetch --tags && git checkout v1.1.0 && deploy/temu deploy v1.1.0
```

Urutannya: ambil image, periksa pengaturan, buat backup, migrasi database, jalankan container API baru di samping yang lama, tunggu sampai sehat, hentikan yang lama, ganti Nginx, lalu buka situs lewat TLS. API diganti tanpa galat; Nginx menutup pintu kurang dari sedetik.

Bila versi baru tidak sehat, versi lama tetap berjalan. Untuk kembali atas keputusan sendiri:

```bash
deploy/temu rollback
```

**Skema database tidak ikut mundur.** API versi lama menerima skema yang lebih baru, karena itu setiap migrasi harus tetap bisa dipakai versi sebelumnya: tambah kolom dulu, hapus yang lama satu rilis kemudian. Bila migrasi itu sendiri merusak data: **`deploy/temu rollback` dulu**, baru [pulihkan](runbooks/database-restore.md) backup yang dibuat tepat sebelumnya. Bila urutannya dibalik, versi baru menjalankan migrasi yang sama lagi pada data yang baru dipulihkan. Migrasi yang gagal di tengah: lihat [site-down.md](runbooks/site-down.md) bagian 7.

## Merilis versi

Tag di `main` menjalankan seluruh CI, lalu membangun, memindai, dan menerbitkan tiga image dengan SBOM. Tidak ada yang dipasang ke server.

```bash
git tag -a v1.1.0 -m "v1.1.0" && git push origin v1.1.0
```

Mencoba tanpa menerbitkan: jalankan workflow **Release** dari halaman Actions.

## Mengubah pengaturan

Ubah `deploy/.env`, lalu jalankan `deploy/temu deploy` tanpa versi. Arti setiap variabel ada di `deploy/env.example` dan [configuration.md](configuration.md).

## Backup

Setiap hari pukul 02.30 WIB (`BACKUP_AT`, dalam UTC), sebelum setiap pembaruan, dan bila yang terakhir lebih dari sehari. Backup dienkripsi dengan [age](https://age-encryption.org) saat ditulis; server hanya memegang kunci publik. Yang lebih tua dari `BACKUP_RETENTION_DAYS` dihapus, tetapi tiga yang terbaru selalu disimpan.

Isi `BACKUP_S3_*` dengan bucket di perusahaan lain daripada servernya. Tanpa itu backup hilang bersama servernya. Beri kunci akses itu izin tulis saja bila penyedianya mendukung, dan aktifkan versioning, supaya penyusup di server tidak bisa menghapus backup lama; hapus yang lama dengan aturan bucket.

```bash
deploy/temu backup
```

```bash
deploy/temu backups
```

Foto tidak ada di backup ini. Aktifkan versioning di bucket foto.

Kehilangan data paling banyak satu hari. Pembayaran setelah backup terakhir bisa ditemukan kembali di Midtrans.

## Monitoring

`COMPOSE_PROFILES=monitoring` menjalankan Prometheus, Alertmanager, dan Grafana. Grafana hanya terbuka di server sendiri; masuk sebagai `admin` dengan `GRAFANA_PASSWORD`:

```bash
ssh -L 3000:localhost:3000 server
```

Lalu buka <http://localhost:3000/d/temu>. Setiap alert menyebut runbook-nya. Isi `ALERT_*` dengan akun email lain daripada yang dipakai aplikasi.

Alert ini berjalan di server yang sama, jadi server yang mati tidak bisa melapor. Pasang satu pemantau dari luar (UptimeRobot, Better Stack, atau sejenisnya) untuk `https://DOMAIN/api/health/ready`.

## Batas

- Satu server berarti satu titik gagal. Bila server mati, pemulihannya instalasi baru ditambah restore.
- PostgreSQL ada di server yang sama. Bila dipindah ke layanan terkelola, jangan pakai PgBouncer mode transaksi: ketersediaan langsung memakai `LISTEN`.
- HSTS berlaku setahun dan mencakup semua subdomain. Pastikan subdomain lain juga memakai HTTPS sebelum memasang sertifikat.
