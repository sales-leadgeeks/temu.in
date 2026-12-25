# Gangguan pembayaran

Alert: `MidtransFails`, `PaymentsUnchecked`, `HoldsNotReleased`, `RefundsWaitForAPerson`.

## Apa yang terjadi dengan sendirinya

- Bila transaksi tidak bisa dibuat, booking dibatalkan dan waktunya bebas lagi. Pelanggan melihat pesan untuk mencoba lagi.
- Webhook yang hilang tidak menghilangkan booking: job rekonsiliasi menanyakan setiap pembayaran terbuka ke Midtrans.
- Booking yang belum dibayar tetap berakhir tepat waktu, juga selama Midtrans tidak menjawab. Bila ternyata sudah dibayar, booking itu diaktifkan lagi setelah Midtrans kembali, atau uangnya dikembalikan penuh bila waktunya sudah diambil orang lain.
- Refund yang gagal diulang dengan kunci yang sama, jadi tidak pernah dua kali.

Karena itu: cari penyebabnya, jangan mengubah pembayaran di database.

## 1. Midtrans atau kita?

Lihat <https://midtrans.com/status>, lalu log kita:

```bash
deploy/temu compose logs --since 30m backend | grep -i midtrans | tail -n 20
```

- `401` atau `403`: Server Key salah atau dicabut. Perbaiki `MIDTRANS_SERVER_KEY`, lalu `deploy/temu deploy`.
- Webhook ditolak karena tanda tangan: `MIDTRANS_SIGNATURE_KEY` salah. Pembayaran tetap selesai lewat rekonsiliasi, hanya lebih lambat.
- Timeout atau `5xx`: tunggu Midtrans.

## 2. Pembayaran yang belum diperiksa

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "SELECT id, booking_id, order_id, status, amount, next_check_at, check_count FROM payments WHERE next_check_at < now() - interval '10 minutes' ORDER BY next_check_at LIMIT 20"
```

Setelah penyebabnya hilang, minta semuanya diperiksa sekarang juga:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "UPDATE payments SET next_check_at = now() WHERE next_check_at IS NOT NULL"
```

## 3. Refund

Yang `manual_required` tidak bisa dikembalikan lewat API (misalnya transfer bank). Transfer uangnya, lalu tutup di **Admin → Pengembalian dana** dengan nomor referensinya.

Refund yang terus gagal beserta alasannya:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "SELECT id, booking_id, amount, status, attempts, last_error FROM refunds WHERE status IN ('pending', 'processing') AND attempts > 3"
```

## 4. Chargeback sebagian

Midtrans tidak menyebut jumlahnya, jadi aplikasi hanya mencatat galat `a bank took back part of a payment` beserta `payment_id`. Cari jumlahnya di dashboard Midtrans. Sampai ada cara mencatatnya di aplikasi, kurangi jumlah itu dari pencairan usaha berikutnya dan tulis alasannya di referensi pencairan.
