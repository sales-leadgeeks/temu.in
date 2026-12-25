# Memulihkan database

Alert: `BackupOld`.

## Data rusak, server masih hidup

Pilih backup, biasanya yang terakhir sebelum kejadian (waktunya UTC):

```bash
deploy/temu backups
```

Salin kunci privat ke komputer Anda sebagai `key.txt` dan kirim lewat SSH, supaya tidak pernah tersimpan di server:

```bash
ssh server 'cd /opt/temu.in && deploy/temu restore temu-20270101T193000Z.dump.age' < key.txt
```

Backup dipulihkan ke database baru di samping yang lama. Baru setelah utuh keduanya ditukar, jadi situs mati kurang dari semenit dan database lama tetap ada sebagai `temu_in_before_<waktu>`. Kunci yang salah atau backup yang rusak tidak mengubah apa pun.

## Server hilang

Pasang server baru menurut [deployment.md](../deployment.md) dengan versi yang sama dan isi `deploy/.env` yang lama, termasuk `BACKUP_S3_*` dan **`DATA_ENCRYPTION_KEY`**. Tanpa kunci itu rekening pencairan dan autentikator tidak bisa dibaca. Karena itu simpan salinan `deploy/.env` di pengelola kata sandi. Lalu jalankan perintah restore di atas; backup diambil dari S3.

## Setelah restore

Semua yang terjadi setelah backup hilang dari aplikasi, tetapi uangnya sudah bergerak. **Jangan mentransfer apa pun, refund maupun pencairan, sebelum daftar ini selesai.**

`deploy/temu restore` sudah meminta setiap pembayaran 120 hari terakhir diperiksa ulang ke Midtrans, jadi refund yang dikirim lewat Midtrans setelah backup dikenali dalam beberapa menit. Sisanya harus dibandingkan dengan database lama, bila masih terbaca (ganti nama dan waktunya dengan yang ditampilkan `restore`):

1. **Pembayaran yang hilang.** Untuk setiap order yang tidak ada di database baru: refund dari dashboard Midtrans dan hubungi pelanggannya. Webhook untuk order yang tidak dikenal ditolak, jadi uangnya tidak pernah tercatat diam-diam.

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in_before_20270102030405 -c "SELECT p.order_id, p.received_amount, p.status, b.customer_name, b.booking_date, b.start_time FROM payments p LEFT JOIN bookings b ON b.id = p.booking_id WHERE p.updated_at > '2027-01-01 19:30+00' AND p.received_amount > 0"
```

2. **Refund yang sudah ditransfer dengan tangan.** Di aplikasi refund ini menunggu lagi. Tutup dengan referensi yang lama, jangan ditransfer dua kali.

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in_before_20270102030405 -c "SELECT id, booking_id, amount, status, reference, completed_at FROM refunds WHERE completed_by IS NOT NULL AND completed_at > '2027-01-01 19:30+00'"
```

3. **Pencairan yang sudah ditransfer.** Yang di aplikasi masih menunggu: tandai lunas dengan referensi yang lama. Hanya yang sama sekali tidak ada di aplikasi yang dicatat dengan SQL dari [HUMAN-ACTIONS](../production/HUMAN-ACTIONS.md) bagian 9.

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in_before_20270102030405 -c "SELECT w.id, s.business_name, w.amount, w.status, w.note, w.closed_at FROM payouts w JOIN service_providers s ON s.id = w.provider_id WHERE w.created_at > '2027-01-01 19:30+00' OR w.closed_at > '2027-01-01 19:30+00'"
```

4. **Penghapusan akun** setelah backup harus diulang.

Bila database lama tidak terbaca, bandingkan dengan unduhan transaksi dari dashboard Midtrans dan mutasi rekening bank.

## Backup tidak dibuat

```bash
deploy/temu compose logs --since 48h backup | tail -n 20
```

```bash
deploy/temu backup
```

## Latihan

CI memulihkan backup sungguhan pada setiap perubahan. Latih juga dengan kunci privat Anda sendiri, minimal tiap tiga bulan: itulah satu-satunya bukti bahwa kuncinya masih ada. Perintah ini memulihkan ke database terpisah tanpa menyentuh yang dipakai:

```bash
deploy/temu compose exec -T postgres psql -U postgres -c 'CREATE DATABASE latihan OWNER temu'
```

```bash
ssh server 'cd /opt/temu.in && deploy/temu compose run --rm -T backup restore temu-20270101T193000Z.dump.age latihan' < key.txt
```

```bash
deploy/temu compose exec -T postgres psql -U postgres latihan -c 'SELECT count(*), max(created_at) FROM bookings'
```

```bash
deploy/temu compose exec -T postgres psql -U postgres -c 'DROP DATABASE latihan'
```
