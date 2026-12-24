# Status pekerjaan produksi

File ini adalah memori kerja: perbarui dalam commit yang sama dengan pekerjaan yang dijelaskannya.
Status: `todo`, `doing`, `done`, `blocked`. Kolom commit berisi subject commit (hash belum diketahui saat commit dibuat; cari dengan `git log --grep`).

## Lingkungan sesi

- Mulai dari commit `6da3d15` (2026-12-24). Tidak ada `.env`, kredensial, atau staging.
- PostgreSQL 16 dan Redis 7 native, Docker tersedia setelah `dockerd` dijalankan manual.
- `vuln.go.dev` diblokir oleh jaringan sesi. `govulncheck` dijalankan dengan `-db file://...` dari index yang dibangun dari module `golang.org/x/vulndb` (cara: `scripts/vulndb.sh`; `scripts/gate.sh` memakainya otomatis).

## Baseline (sebelum perubahan apa pun)

| Pemeriksaan | Hasil |
|---|---|
| gofmt, vet, build | lulus |
| `go test -race` + integrasi | lulus, 65 detik |
| coverage gate | lulus (booking 70,5%, payment 70,0%, availability 90,8%, auth 80,3%) |
| govulncheck | GAGAL: 6 advisory `golang.org/x/net` 0.59.0 |
| `npm audit --omit=dev --audit-level=high` | GAGAL: 4 high (`follow-redirects`/`axios`, `zod`), 1 moderate |
| gen:api diff, lint, test (43), build | lulus; satu chunk JS 533 kB |


## Fase 0: Fondasi

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| F1 | CI hijau | blocked | `fix(deps): clear published advisories` | semua job CI lulus lokal; GitHub Actions melaporkan 0 run (lihat HUMAN-ACTIONS 1), dicoba lagi tiap akhir fase |
| F2 | Repo bersih | done | `chore(repo): remove generated and dead files` | `git status` kosong setelah `npm run build`; CI memeriksanya |
| F3 | Pengembangan satu perintah | done | `feat(dev): one-command stack with seed and fake Midtrans` | `docker compose up -d --build` lalu `scripts/smoke.sh` lulus di sesi ini; job CI `stack` |
| F4 | Server Midtrans palsu | done | `feat(dev): one-command stack with seed and fake Midtrans` | booking berbayar menjadi `confirmed/paid` tanpa kredensial; image produksi hanya berisi `api` dan `migrate` |

## Fase 1: Cacat pada kode yang ada

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| B1 | Slot terisi masih ditawarkan | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestTakenSlotsAreNotOffered`, `TestSlots` |
| B2 | Pembayaran gagal memblokir slot | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestOnlyActiveBookingsHoldTheirSlot` untuk setiap status, constraint `bookings_no_overlap` |
| B3 | Booking belum dibayar tidak kedaluwarsa | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestUnpaidBookingExpires`, `TestLatePayment` (slot bebas, terisi, lewat, dibatalkan) |
| B4 | Booking di masa lalu diterima | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestBookingRules`, `TestReschedule`, `TestCheckRules` |
| B5 | Zona waktu | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestProviderTimezoneDecidesDates`, `TestInstant`; label zona di UI menyusul bersama C4 |
| B6 | Pengiriman ganda (Idempotency-Key) | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestConcurrentRequestsForOneSlot` (50 permintaan, 1 booking, tanpa 500), `TestIdempotencyKey` |
| B7 | Pengingat basi | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestReminders`, `TestStaleRemindersAreNotDelivered` |
| P1 | Transaksi yatim | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestSlotConflictNeverReachesTheGateway`, `TestGatewayFailureReleasesTheSlot` |
| P2 | Refund | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestCancellationRefunds`, `TestConcurrentCancellationsRefundOnce`, `TestRefundWhoseAnswerWasLost`; UI antrean admin di C7 |
| P3 | Bayar ulang | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestPayAgainAfterTheAttemptEnded`, `TestConcurrentPayOpensOnePage`; `create-intent` dan `confirm` dihapus |
| P4 | Rekonsiliasi | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestReconciliationFindsLostNotifications` |
| P5 | Tipe uang BIGINT | done | `fix(services): store prices as whole rupiah` | `TestMigrationsRoundTripWithData`, `TestPriceValidation` |
| S1 | Token plaintext | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestPasswordReset`, `TestEmailVerification` (10 permintaan paralel, 1 berhasil), migrasi menghash token lama |
| S2 | Sesi | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestSessionLivesAsLongAsConfigured`, `TestReusedRefreshTokenEndsTheSession`, `TestConcurrentTabsStaySignedIn` |
| S3 | Rate limit dapat dilewati | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestLimitsCannotBeBypassedWithAHeader`, `TestFallsBackWhenRedisIsDown`, `TestLoginIsRateLimited` |
| S4 | Konfigurasi produksi tidak aman | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestProductionRefusesUnsafeSettings`, `TestEveryProblemIsListedWithoutValues`; dijalankan juga pada image |
| S5 | Server HTTP | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestShutdownDrainsRequestsAndJobs`, `TestBodyLimit`, `TestEveryResponseIsHardened` |
| S6 | Akun | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestCheckPassword`, `TestRoleAndSuspensionApplyAtOnce`, migrasi 000010 menggabungkan akun kembar |
| W1 | Password salah menggantung form login | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `session.test.tsx`: password salah tidak menggantung, satu refresh untuk permintaan paralel, token tidak disimpan |
| W2 | Konten palsu | doing |  | dikerjakan bersama pembangunan ulang frontend (lihat DECISIONS) |
| W3 | Alur pembayaran UI | doing |  | idem; API siap |
| W4 | Kebutuhan dasar yang hilang | doing |  | idem; guard admin selesai |
| T1 | E2E Playwright (dasar di fase 1, diperluas tiap fitur) | todo | | |

## Fase 2: Upgrade

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| U1 | Upgrade dependency mayor | todo | | |
| U2 | Dependabot, scan terjadwal, action dipin SHA | todo | | |
| U3 | Node LTS terbaru | todo | | |

## Fase 3: Produk lengkap

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| C1 | Design system | todo | | |
| C2 | Terjemahan | todo | | |
| C3 | Discovery | todo | | |
| C4 | Alur booking | todo | | |
| C5 | Area pelanggan | todo | | |
| C6 | Area provider | todo | | |
| C7 | Area admin | todo | | |
| C8 | Notifikasi | todo | | |
| C9 | Unggah file | todo | | |
| C10 | Ekspor CSV | todo | | |
| C11 | Privasi dan legal | todo | | |
| C12 | Konsistensi API | todo | | |

## Fase 4: Fitur lanjutan

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| A1 | Staf | todo | | |
| A2 | Ketersediaan langsung (SSE) | todo | | |
| A3 | Daftar tunggu | todo | | |
| A4 | Booking berulang | todo | | |
| A5 | Kode promo | todo | | |
| A6 | Sinkronisasi kalender | todo | | |
| A7 | Keamanan tambahan (TOTP, sesi, Google) | todo | | |
| A8 | Pengingat WhatsApp | todo | | |
| A9 | PWA | todo | | |
| A10 | Widget booking | todo | | |
| A11 | Buku besar pendapatan | todo | | |

## Fase 5: Kualitas dan operasi

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| T2 | Coverage | todo | | |
| T3 | Aksesibilitas | todo | | |
| T4 | Performa | todo | | |
| T5 | SEO | todo | | |
| O1 | Observability | todo | | |
| O2 | Deployment produksi | todo | | |
| O3 | Rilis | todo | | |
| O4 | Backup | todo | | |
| O5 | Dokumentasi | todo | | |

## Item baru yang ditemukan

| ID | Fase | Item | Status | Commit | Bukti |
|---|---|---|---|---|---|
| P6 | 1 | Host Snap salah (`api.*`, seharusnya `app.*`) sehingga transaksi nyata tidak pernah bisa dibuat | done | `feat(dev): one-command stack...` | `TestSnapHostIsDerivedFromCoreHost` |
| P7 | 1 | Verifikasi webhook memakai Server Key; sejak 28 Okt 2026 Midtrans memakai Signature Secret Key | done | `feat(dev): one-command stack...` | `TestMidtransWebhookSignature` |
| P8 | 1 | `deny` dianggap final padahal pelanggan boleh mencoba lagi pada order yang sama | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestDeniedPaymentCanBeRetried` |
| O6 | 0 | Log GORM memuat parameter query (email, hash token) | done | `feat(dev): one-command stack...` | `ParameterizedQueries` di `database.Connect` |
| S7 | 1 | Layanan gratis (harga 0) ditolak API karena validasi `required` | done | `fix(services): store prices as whole rupiah` | `TestPriceValidation` |
| P9 | 1 | Slot jam buka tambahan ditawarkan tetapi ditolak saat dibooking | done | `feat(booking): hold slots, settle payments and refund in one model` | `TestExtraOpeningHoursCanBeBooked` |
| P10 | 1 | Uang yang sudah diterima untuk booking batal atau tanpa booking tidak pernah dikembalikan | done | `feat(booking): hold slots, settle payments and refund in one model` | migrasi 000008 memasukkannya ke antrean manual; `TestMigrationsRoundTripWithData` |
| P11 | 1 | Temuan review: refund ganda lewat dashboard Midtrans, void kartu diabaikan, uang lama terlewat migrasi | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `recovery_test.go`, termasuk uji empat replika `TestMoneyMatchesEveryOutcome` |
| P12 | 1 | Gateway yang menggantung menahan slot kedaluwarsa | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestHangingGatewayDoesNotKeepSlots` |
| O7 | 1 | Koneksi database tidak dibatasi per proses | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | maksimal 20 per replika di `database.Connect` |
