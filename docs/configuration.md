# Variabel lingkungan

Penjelasan dan nilai pengembangan ada di `backend/.env.example`; untuk server ada di `deploy/env.example`. Sebuah test memastikan setiap variabel API ada di berkas-berkas itu dan di halaman ini. Di luar pengembangan API menolak berjalan dengan nilai yang kosong, bawaan, atau tidak aman, dan menyebut semuanya sekaligus:

```bash
docker run --rm --env-file nama.env --entrypoint /bin/api ghcr.io/sales-leadgeeks/temu.in/backend:v1.0.0 check
```

## API

| Variabel | Bawaan | Arti |
|---|---|---|
| `APP_ENV` | wajib | `development`, `dev`, `local`, `test`: aturan longgar. Nama lain: aturan produksi |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `PORT` | `8080` | port HTTP |
| `DATABASE_URL` | wajib | alamat PostgreSQL |
| `REDIS_URL` | wajib | alamat Redis |
| `FRONTEND_BASE_URL` | `http://localhost:5173` | alamat publik, dipakai di email dan halaman kembali pembayaran |
| `ALLOWED_ORIGINS` | `http://localhost:5173` | origin yang boleh memanggil API, dipisah koma |
| `SEARCH_INDEXING` | `true` | `false` menjauhkan mesin pencari |
| `TRUSTED_PROXIES` | kosong | IP atau CIDR yang boleh mengisi `X-Forwarded-For` |
| `RATE_LIMIT_REQUESTS`, `RATE_LIMIT_WINDOW` | `300`, `1m` | batas umum per alamat |
| `JWT_SECRET` | wajib | menandatangani access token |
| `ACCESS_TOKEN_TTL`, `REFRESH_TOKEN_TTL` | `15m`, `168h` | umur token |
| `DATA_ENCRYPTION_KEY`, `DATA_ENCRYPTION_KEY_PREVIOUS` | wajib, kosong | enkripsi autentikator dan rekening |
| `BOOKING_HOLD` | `30m` | lama waktu ditahan tanpa pembayaran |
| `PLATFORM_FEE_PERCENT` | `0` | bagian Temu.in dari booking daring |
| `MIDTRANS_BASE_URL` | sandbox | alamat Core API |
| `MIDTRANS_SERVER_KEY` | wajib di produksi | kunci API |
| `MIDTRANS_SIGNATURE_KEY`, `MIDTRANS_SIGNATURE_KEY_PREVIOUS` | wajib di produksi, kosong | memeriksa webhook |
| `EMAIL_PROVIDER` | `sendgrid` | `sendgrid` atau `smtp` |
| `EMAIL_FROM`, `EMAIL_FROM_NAME` | `no-reply@temu.in`, `Temu.in` | pengirim |
| `SUPPORT_EMAIL` | wajib di produksi | alamat bantuan: tampil di aplikasi, dan tujuan balasan email |
| `SENDGRID_API_KEY` | – | untuk `sendgrid` |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_TLS` | –, `587`, –, –, `starttls` | untuk `smtp` |
| `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY` | –, `us-east-1`, `temu-in`, –, – | bucket foto |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | kosong | masuk dengan Google; kosong berarti mati |
| `GOOGLE_AUTH_URL`, `GOOGLE_TOKEN_URL` | milik Google | hanya untuk server palsu |
| `WHATSAPP_ACCESS_TOKEN`, `WHATSAPP_PHONE_NUMBER_ID` | kosong | pengingat WhatsApp; kosong berarti mati |
| `WHATSAPP_TEMPLATE` | `temu_in_pengingat_janji` | nama templat yang disetujui Meta |
| `WHATSAPP_BASE_URL` | milik Meta | hanya untuk server palsu |
| `METRICS_ADDR` | kosong | alamat metrics Prometheus, jangan dipublikasikan |
| `OTEL_EXPORTER_OTLP_ENDPOINT`, `TRACE_SHARE` | kosong, `0.1` | tracing |
| `SENTRY_DSN`, `APP_RELEASE` | kosong, `dev` | laporan galat |
| `ADMIN_SEED`, `ADMIN_EMAIL`, `ADMIN_PASSWORD` | `false` | admin pertama, dibuat oleh `cmd/migrate` |

## Build dan pengembangan web

| Variabel | Arti |
|---|---|
| `VITE_RELEASE` | argumen build: versi di laporan galat |
| `VITE_API_PROXY` | alamat API untuk `npm run dev`, bawaan `http://localhost:8080` |
| `E2E_BASE_URL` | alamat yang diuji Playwright, bawaan `http://localhost:5173` |

## Backup

`DATABASE_URL`, `BACKUP_RECIPIENT`, `BACKUP_DIR`, `BACKUP_RETENTION_DAYS`, `BACKUP_AT`, `BACKUP_S3_ENDPOINT`, `BACKUP_S3_REGION`, `BACKUP_S3_BUCKET`, `BACKUP_S3_FOLDER`, `BACKUP_S3_ACCESS_KEY`, `BACKUP_S3_SECRET_KEY`, `METRICS_ADDR`: lihat `deploy/env.example`.

## Test

`TEST_DATABASE_URL`, `REQUIRE_INTEGRATION`, `TEST_S3_ENDPOINT` (dan `_REGION`, `_BUCKET`, `_ACCESS_KEY`, `_SECRET_KEY`), `MIDTRANS_SANDBOX_SERVER_KEY`, `SENDGRID_SANDBOX_*`: lihat akhir `backend/.env.example`.

Test browser memakai alamat stack pengembangan. `E2E_BASE_URL`, `E2E_DATABASE_URL`, `E2E_MAILPIT_URL`, `E2E_MIDTRANS_URL`, dan `E2E_WHATSAPP_URL` mengubahnya. Server palsu (`cmd/fakes`) membaca `FAKE_MIDTRANS_PUBLIC_URL` dan `FAKE_MIDTRANS_WEBHOOK_URL`.
