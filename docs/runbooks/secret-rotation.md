# Mengganti rahasia

Ubah nilainya di `deploy/.env`, terapkan dengan `deploy/temu deploy`, lalu cabut nilai lama di layanan asalnya. Buat nilai acak dengan `openssl rand -hex 32`.

| Variabel | Akibat | Yang khusus |
|---|---|---|
| `JWT_SECRET` | tidak terasa: aplikasi web langsung meminta token baru dengan sesinya | – |
| `DATA_ENCRYPTION_KEY` | tidak ada bila urutannya benar | lihat di bawah |
| `DATABASE_PASSWORD`, `POSTGRES_PASSWORD` | tidak ada | lihat di bawah |
| `REDIS_PASSWORD` | rate limit mulai dari nol | – |
| `MIDTRANS_SERVER_KEY` | pembayaran gagal sampai diterapkan | ganti di jam sepi |
| `MIDTRANS_SIGNATURE_KEY` | tidak ada | pindahkan nilai lama ke `MIDTRANS_SIGNATURE_KEY_PREVIOUS`, kosongkan sehari kemudian |
| `SENDGRID_API_KEY`, `SMTP_PASSWORD`, `S3_*`, `WHATSAPP_ACCESS_TOKEN`, `GOOGLE_CLIENT_SECRET` | tidak ada | buat yang baru dulu, cabut yang lama setelah diterapkan |
| `BACKUP_RECIPIENT` | backup berikutnya memakai kunci baru | simpan kunci privat lama selama backup lama masih ada |
| `GRAFANA_PASSWORD` | – | hanya dibaca saat Grafana pertama kali dijalankan |

Bila seluruh `deploy/.env` bocor, ganti semuanya, dan akhiri juga semua sesi (lihat [compromised-admin.md](compromised-admin.md)).

## DATA_ENCRYPTION_KEY

Kunci ini membuka rahasia autentikator dan nomor rekening pencairan.

1. Pindahkan nilai lama ke `DATA_ENCRYPTION_KEY_PREVIOUS`, isi yang baru, lalu `deploy/temu deploy`.
2. Job `reseal-secrets` menulis ulang semuanya saat API dimulai dan tiap enam jam. Pastikan ia selesai tanpa galat:

```bash
deploy/temu compose logs --since 7h backend | grep -c 'reseal-secrets.*error' || true
```

3. Kosongkan `DATA_ENCRYPTION_KEY_PREVIOUS` dan `deploy/temu deploy` lagi. Simpan nilai lama selama backup lama masih ada, karena isinya masih memakai kunci itu.

## Kata sandi database

Kata sandi di `deploy/.env` hanya dipakai saat database dibuat, jadi ubah juga di PostgreSQL. Koneksi yang terbuka tetap berjalan sampai API diganti.

```bash
new="$(openssl rand -hex 32)"
printf "ALTER ROLE temu PASSWORD '%s';\n" "$new" | deploy/temu compose exec -T postgres psql -U postgres
sed -i "s/^DATABASE_PASSWORD=.*/DATABASE_PASSWORD=$new/" deploy/.env
deploy/temu deploy
```

Untuk `POSTGRES_PASSWORD` sama, dengan `ALTER ROLE postgres`.

## Grafana

```bash
deploy/temu compose exec grafana grafana cli admin reset-admin-password "$(sed -n 's/^GRAFANA_PASSWORD=//p' deploy/.env)"
```
