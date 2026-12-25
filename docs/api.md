# API

Spesifikasi lengkap: `backend/openapi/openapi.yaml`, disajikan di `/api/openapi.yaml`. Test kontrak menolak rute yang tidak ada di sana, dan sebaliknya. Halaman ini memuat aturan yang berlaku untuk semuanya.

## Masuk

`POST /api/auth/login` memberi `token` (15 menit) dan cookie refresh. Kirim token sebagai `Authorization: Bearer …`. `POST /api/auth/refresh` memberi token baru dari cookie. Akun dengan autentikator menerima `two_factor_required` dan mengulang dengan `code`.

```bash
token="$(curl -s http://localhost:8080/api/auth/login -H 'Content-Type: application/json' -d '{"email":"budi@temu.test","password":"kata-sandi-lokal"}' | sed 's/.*"token":"\([^"]*\)".*/\1/')"
curl -s http://localhost:8080/api/bookings -H "Authorization: Bearer $token"
```

## Galat

```json
{ "error": "the provider does not offer this time", "code": "slot_not_offered" }
```

`details` hanya ada bila berguna. `code` stabil dan aman untuk dipakai program; `error` untuk manusia dan bisa berubah. Status: `400` isi salah, `401` belum masuk, `403` bukan haknya, `404` tidak ada, `409` bertabrakan dengan keadaan sekarang, `429` terlalu sering (lihat `Retry-After`), `5xx` coba lagi. Setiap jawaban membawa `X-Request-ID` yang juga ada di log.

## Daftar

`page` mulai dari 1, `limit` paling banyak 100. Jawaban memuat `"pagination": {"page": 1, "limit": 20, "total": 57}`.

## Uang dan waktu

Rupiah utuh sebagai bilangan bulat. `booking_date` dan `start_time` adalah jam dinding di zona waktu usaha (`timezone` di profilnya); kolom yang berakhiran `_at` adalah saat dalam UTC.

## Membuat booking

Kirim `Idempotency-Key` (misalnya UUID) dan pakai kunci yang sama saat mengulang: jawaban pertama dikembalikan dan tidak ada booking kedua. Harga dan durasi tidak pernah dikirim; server yang menentukan.

## Webhook Midtrans

`POST /api/payments/webhook`. Tanda tangan diperiksa, lalu statusnya dibaca dari API Midtrans; isi webhook sendiri tidak dipercaya.
