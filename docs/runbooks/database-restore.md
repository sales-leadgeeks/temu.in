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

Semua yang terjadi setelah backup hilang dari aplikasi, tetapi uangnya tidak hilang dari Midtrans.

1. Bila database lama masih terbaca, daftar pembayaran yang hilang (ganti nama database dan waktunya):

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in_before_20270102030405 -c "SELECT p.order_id, p.received_amount, p.status, b.customer_name, b.booking_date, b.start_time FROM payments p LEFT JOIN bookings b ON b.id = p.booking_id WHERE p.updated_at > '2027-01-01 19:30+00' AND p.received_amount > 0"
```

2. Bila tidak, unduh transaksi sejak waktu backup dari dashboard Midtrans dan bandingkan `order_id`-nya dengan tabel `payments`.
3. Untuk setiap pembayaran yang tidak dikenal: refund dari dashboard Midtrans, dan hubungi pelanggannya. Webhook untuk order yang tidak dikenal ditolak, jadi uangnya tidak pernah tercatat diam-diam.
4. Pencairan yang ditransfer setelah backup harus dicatat lagi: [HUMAN-ACTIONS](../production/HUMAN-ACTIONS.md) bagian 9.
5. Penghapusan akun setelah backup harus diulang.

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
