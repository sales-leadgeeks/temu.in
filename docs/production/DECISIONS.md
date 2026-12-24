# Keputusan

Keputusan yang tidak tercakup dalam brief, dua atau tiga baris per keputusan.

## F1. Toolchain Go 1.27.5, bukan 1.27.1

Standard library 1.27.1 memiliki advisory yang terjangkau (`net/http`, `encoding/json`, `crypto/x509`) dan baru diperbaiki sampai 1.27.5. CI memakai versi dari `go.mod`, jadi tanpa kenaikan ini `govulncheck` tetap merah. Perubahan hanya patch.

## F1. React Router 7 dan Zod 4 dimajukan dari fase 2

`npm audit` kini menandai `react-router` 6 dan `zod` 3 sebagai high tanpa perbaikan di major lama. Keduanya dinaikkan di F1 karena CI tidak bisa hijau tanpanya. `.trivyignore` dihapus karena semua entrinya sudah tidak berlaku.

## Kontrak Midtrans

`docs.midtrans.com` tidak dapat dibuka dari jaringan sesi ini. Fakta berikut berasal dari SDK resmi `github.com/midtrans/midtrans-go` v1.3.8 dan kutipan hasil pencarian atas dokumentasi resmi, bukan dari memori dan bukan dari pengujian terhadap layanan nyata.

- Snap berada di `app.(sandbox.)midtrans.com`, Core API di `api.(sandbox.)midtrans.com`. Host Snap diturunkan dari `MIDTRANS_BASE_URL` seperti pada SDK.
- `signature_key` = SHA512(order_id + status_code + gross_amount + **Signature Secret Key**). Sebelum 28 Oktober 2026 kuncinya adalah Server Key ([Access Keys](https://docs.midtrans.com/docs/access-keys)). Kunci lama dapat diterima selama rotasi lewat `MIDTRANS_SIGNATURE_KEY_PREVIOUS`; tidak ada fallback ke Server Key.
- `deny` tidak final: pelanggan dapat mencoba lagi pada order yang sama dan pembayaran masih bisa berhasil.
- Notifikasi bisa ganda dan tidak berurutan; status API adalah sumber kebenaran ([Best practices](https://docs.midtrans.com/reference/best-practices-to-handle-notification)).
- Core API dapat menjawab HTTP 200 dengan `status_code` 404/412 di body. Order yang belum memilih metode pembayaran dijawab 404.
- Refund lewat API: credit_card, gopay, shopeepay, dana, ovo, qris, kredivo, akulaku. Transfer bank dan gerai tidak. `refund_key` yang sama dijawab 406 ([Refund](https://docs.midtrans.com/reference/refund-transaction)).

## F4. Midtrans palsu berupa package dan binary terpisah

`internal/fakemidtrans` dipakai langsung oleh test Go dan dijalankan sebagai `cmd/fakemidtrans` di stack pengembangan. Binary itu hanya ada di stage Docker `dev-tools`.

## F3. Satu Nginx, bukan dua

Stack lama memiliki reverse proxy di depan Nginx milik frontend yang juga meneruskan `/api`. Pengembangan cukup dengan Nginx frontend; reverse proxy TLS untuk produksi dibuat di O2.

## Email: isi selalu dirender di aplikasi

Template dinamis SendGrid (`SENDGRID_*_TEMPLATE_ID`) dihapus. Dengan dua penyedia email, template di SendGrid menjadi sumber isi kedua yang pasti berbeda. Click tracking dimatikan karena akan menulis ulang tautan yang memuat token reset dan verifikasi.
