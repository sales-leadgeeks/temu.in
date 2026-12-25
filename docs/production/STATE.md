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
| F1 | CI hijau | done | `ci: scan for secrets before pushing` | GitHub Actions run 51684686947 pada `a64eeb4`: semua job hijau, termasuk 57 test browser |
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
| P5 | Tipe uang BIGINT | done | `fix(services): store prices as whole rupiah` | `TestMigrationsRoundTripWithData`, `TestPriceValidation` (HTTP: 0 sampai 99.999.999, pecahan dan teks ditolak) |
| S1 | Token plaintext | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestPasswordReset`, `TestEmailVerification` (10 permintaan paralel, 1 berhasil), migrasi menghash token lama |
| S2 | Sesi | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestSessionLivesAsLongAsConfigured`, `TestReusedRefreshTokenEndsTheSession`, `TestConcurrentTabsStaySignedIn` |
| S3 | Rate limit dapat dilewati | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestLimitsCannotBeBypassedWithAHeader`, `TestFallsBackWhenRedisIsDown`, `TestLoginIsRateLimited` |
| S4 | Konfigurasi produksi tidak aman | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestProductionRefusesUnsafeSettings`, `TestEveryProblemIsListedWithoutValues`; dijalankan juga pada image |
| S5 | Server HTTP | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestShutdownDrainsRequestsAndJobs`, `TestBodyLimit`, `TestEveryResponseIsHardened` |
| S6 | Akun | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `TestCheckPassword`, `TestRoleAndSuspensionApplyAtOnce`, migrasi 000010 menggabungkan akun kembar |
| W1 | Password salah menggantung form login | done | `feat(security): sessions, limits, safe config; fix refund edge cases` | `session.test.tsx`: password salah tidak menggantung, satu refresh untuk permintaan paralel, token tidak disimpan |
| W2 | Konten palsu | done | `feat(web): booking, business and administration areas with browser tests` | landing page tanpa angka karangan; form login kosong; `/admin/overview` dari data nyata (`overview` di `report`) |
| W3 | Alur pembayaran UI | done | `feat(web): booking, business and administration areas with browser tests` | E2E: bayar, ditolak lalu bayar ulang, meninggalkan halaman bayar; `booking.test.tsx`: alamat kembali tidak dipercaya |
| W4 | Kebutuhan dasar yang hilang | done | `feat(web): booking, business and administration areas with browser tests` | E2E: tautan `/p/:slug/book?service=`, 404, guard admin; `session.test.tsx`; MSW hanya untuk test |
| T1 | E2E Playwright (dasar di fase 1, diperluas tiap fitur) | done | `feat(web): support contact and complete privacy and terms pages` | 17 berkas spesifikasi, 89 lulus, 0 gagal, 1 dilewati (hanya untuk satu ukuran layar), 378 detik, terhadap image produksi dengan Midtrans palsu dan Mailpit; berjalan di CI |

## Fase 2: Upgrade

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| U1 | Upgrade dependency mayor | done | `feat(web): booking, business and administration areas with browser tests` | React Router 7.18, Tailwind 4, MSW 2, TanStack Query 5, React 19, Vite 8; `golang-jwt` v5; `npm audit` 0 |
| U2 | Dependabot, scan terjadwal, action dipin SHA | done | `feat(web): booking, business and administration areas with browser tests` | `.github/dependabot.yml`, `security.yml` (Senin 04.17 WIB), semua action dipin SHA, actionlint bersih |
| U3 | Node LTS terbaru | done | `feat(web): booking, business and administration areas with browser tests` | Node 26 LTS di `.nvmrc`, dipakai CI dan Dockerfile |

## Fase 3: Produk lengkap

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| C1 | Design system | done | `feat(web): booking, business and administration areas with browser tests` | token di `styles/index.css`, komponen `components/ui`; axe lulus terang dan gelap; pemeriksa lebar halaman 360 px di setiap E2E |
| C2 | Terjemahan | done | `feat(web): booking, business and administration areas with browser tests` | 779 teks, `scripts/check-i18n.mjs` di `npm run lint`; email mengikuti `users.locale` (`TestDeliveryUsesTheRecipientsLanguage`) |
| C3 | Discovery | done | `feat(web): booking, business and administration areas with browser tests` | E2E pencarian dan halaman usaha; `TestSearch`; URL `/p/:slug` |
| C4 | Alur booking | done | `feat(web): booking, business and administration areas with browser tests` | E2E: masuk di tengah alur, slot diambil di saat terakhir, belum verifikasi; `booking.test.tsx` |
| C5 | Area pelanggan | done | `feat(web): booking, business and administration areas with browser tests` | E2E: batal dengan refund, pindah jadwal, favorit, ulasan, profil, kata sandi, struk |
| C6 | Area provider | done | `feat(web): booking, business and administration areas with browser tests` | E2E: daftar usaha sampai booking pertama, walk-in, kalender, foto, aturan, libur, ekspor |
| C7 | Area admin | done | `feat(web): booking, business and administration areas with browser tests` | E2E admin: persetujuan, refund manual, penangguhan, kategori, audit; `admin.test.tsx` |
| C8 | Notifikasi | done | `feat(web): booking, business and administration areas with browser tests` | pusat notifikasi, preferensi, email HTML; `TestEveryTemplateRenders` |
| C9 | Unggah file | done | `feat(marketplace): approvals, search, photos, reports and administration` | `TestS3` terhadap versitygw dan server palsu; `imaging` menolak bom gambar; metadata hilang |
| C10 | Ekspor CSV | done | `feat(marketplace): approvals, search, photos, reports and administration` | `TestExport`: formula, kepemilikan, dan streaming; E2E mengunduh CSV |
| C11 | Privasi dan legal | done | `feat(web): booking, business and administration areas with browser tests` | E2E ekspor dan hapus akun; `TestDeleteCustomer`, `TestDeleteProvider`; halaman hukum bertanda draf, HUMAN-ACTIONS 5 |
| C12 | Konsistensi API | done | `feat(marketplace): approvals, search, photos, reports and administration` | `TestEveryOperation`; semua daftar memakai `paging` (maks 100) |

## Fase 4: Fitur lanjutan

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| A1 | Staf | done | `feat(staff): several people per business with their own hours and services` | `TestAnyoneAvailableUnderLoad` (50 pelanggan, 3 orang, tepat 3 booking), `TestRollbackKeepsStaff`, `TestChoosingAPerson`, `TestHandingOverAnAppointment`; E2E `team.spec.ts` |
| A2 | Ketersediaan langsung (SSE) | done | `feat(live): free times update at once on every open page` | `TestEveryReplicaHearsAboutChanges` (dua replika), `TestStreamsSurviveALostConnection`; E2E `live.spec.ts`; tanpa stream kembali ke polling |
| A3 | Daftar tunggu | done | `feat(waitlist): offer freed times to waiting customers in order` | `waitlist_test.go` (8 test: urutan, habis waktu, tolak, beban 4 replika, malam hari, layanan berbayar); E2E `waitlist.spec.ts` |
| A4 | Booking berulang | done | `feat(series): appointments that repeat every one or two weeks` | `series_test.go` (6 test: bayar satu per satu, tidak dibayar, bentrok, pindah dan batal sisanya, aturan, endpoint); E2E `series.spec.ts` |
| A5 | Kode promo | done | `feat(promo): discount codes of businesses and of Temu.in` | `TestLimitsUnderLoad` (20 pelanggan di 20 usaha, batas tepat), `TestUnusedDiscountsComeBack`, `TestCodeInASeries`; E2E `promo.spec.ts` |
| A6 | Sinkronisasi kalender | done | `feat(calendar): calendar files in emails and private calendar addresses` | `internal/ics`, `internal/calendar` (cabut, ganti, kata sandi baru, penangguhan), E2E `calendar.spec.ts` membaca alamatnya lewat nginx |
| A7 | Keamanan tambahan (TOTP, sesi, Google) | done | `feat(auth): sign in with Google when configured` | `TestTwoFactorSignIn`, `TestCodesCannotBeGuessed`, `TestAdministratorsNeedASecondFactor`, `TestSessionList`, `internal/auth/google_test.go`; E2E `security.spec.ts`, `google.spec.ts` (Google tiruan) |
| A8 | Pengingat WhatsApp | done | `feat(whatsapp): reminders on WhatsApp for people who agree` | `internal/notification/whatsapp_test.go` (persetujuan, nomor, gangguan, pembatalan) dan E2E `whatsapp.spec.ts` terhadap WhatsApp tiruan; belum terhadap Meta |
| A9 | PWA | done | `feat(web): installable app, offline page and booking widget` | E2E `offline.spec.ts`: daftar tampil tanpa jaringan dan hilang setelah keluar; manifest dan ikon diperiksa |
| A10 | Widget booking | done | `feat(web): installable app, offline page and booking widget` | E2E `embed.spec.ts`: widget di situs lain sampai langkah data diri; hanya `/embed/` yang bisa dibingkai (header diperiksa) |
| A11 | Buku besar pendapatan | done | `feat(ledger): balances, a platform fee and payouts` | `internal/ledger` 80%+: `TestMoneyOfABooking`, `TestPayouts` (10 klik serentak, satu pencairan), `TestLedgerMigration`; `World.CheckLedger` mencocokkan buku setelah setiap test booking dan pembayaran; E2E `balance.spec.ts` |

## Fase 5: Kualitas dan operasi

| ID | Item | Status | Commit | Bukti |
|---|---|---|---|---|
| T2 | Coverage | done | `feat(web): support contact and complete privacy and terms pages` | gerbang 80%/60% lulus di CI; 60 test Vitest untuk semua alur penting: booking, promo, bayar lagi, pindah, batal, ulasan, masuk, autentikator, pencairan, hapus akun |
| T3 | Aksesibilitas | done | `feat(web): support contact and complete privacy and terms pages` | axe WCAG 2.2 AA: 0 pelanggaran serius di semua halaman, terang/gelap, desktop/ponsel; booking hanya dengan keyboard; Lighthouse aksesibilitas 100 |
| T4 | Performa | done | `perf(web): faster first page, shorter queries and a documented load test` | `docs/performance.md`: 100.143 booking, 100 permintaan/detik, semua p95 < 300 ms (jam kosong 12 ms); Lighthouse ponsel 93–99 di semua halaman publik; indeks menurut `EXPLAIN` (migrasi 23) |
| T5 | SEO | done | `perf(web): faster first page, shorter queries and a documented load test` | judul, deskripsi, Open Graph, sitemap, robots, data terstruktur; pratinjau tautan diperiksa di stack yang berjalan; Lighthouse SEO 100 di semua halaman yang boleh diindeks |
| O1 | Observability | done | `feat(deploy): production stack with TLS, backups, monitoring and a rehearsal` | metrik, trace, Sentry, 18 aturan alert dengan test `promtool`, dasbor Grafana dimuat dan dilihat; Prometheus membaca kedua replika di `deploy/rehearse.sh` |
| O2 | Deployment produksi | done | `feat(deploy): production stack with TLS, backups, monitoring and a rehearsal` | `deploy/rehearse.sh`: instalasi, TLS 1.2+, HSTS, CSP, satu port masuk, X-Forwarded-For palsu ditolak, migrasi terpisah, 0 galat API saat pembaruan dan rollback |
| O3 | Rilis | done | `perf(web): faster first page, shorter queries and a documented load test` | uji coba di GitHub Actions run 51719174522: tiga image dibangun, dipindai (0 HIGH/CRITICAL), SBOM dibuat; penerbitan ke ghcr.io sendiri belum pernah dijalankan |
| O4 | Backup | done | `feat(deploy): production stack with TLS, backups, monitoring and a rehearsal` | `internal/backup` (dienkripsi, rusak, terpotong, kunci salah, retensi) dan restore sungguhan di `deploy/rehearse.sh`, keduanya di CI |
| O5 | Dokumentasi | done | `feat(deploy): production stack with TLS, backups, monitoring and a rehearsal` | arsitektur, API, variabel (dijaga test), panduan server, 6 runbook; semua perintah runbook dijalankan terhadap stack latihan |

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
| P13 | 3 | CSP produksi memblokir font kecil yang disisipkan Vite sebagai `data:` | done | `feat(web): booking, business and administration areas with browser tests` | ditemukan E2E terhadap image produksi; `assetsInlineLimit: 0` |
| P14 | 3 | Email atau nama panjang melebarkan halaman di ponsel | done | `feat(web): booking, business and administration areas with browser tests` | pemantau lebar halaman di `e2e/tests/support.ts` berjalan pada setiap test |
| P15 | 3 | Image Nginx Alpine membawa 5 kerentanan CRITICAL | done | `feat(web): booking, business and administration areas with browser tests` | `nginx:1.31-trixie`; Trivy image 0 temuan, diperiksa di CI |
| P16 | 3 | CVE-2026-116591 di `klauspost/compress` | done | `feat(web): booking, business and administration areas with browser tests` | versi 1.21.0; Trivy 0 temuan |
| A12 | 4 | Review independen A1: 14 temuan (terberat: usaha yang pernah menghapus layanan tidak bisa menambah orang kedua) | done | `fix(staff): findings of an independent review` | `TestStaffRollbackWithChangesInBetween`, `TestManualBookingsAndPeople`, `TestMovingABookingOfARetiredService`, `TestStaffEndpoints`; indeks `staff_id` 000014 |
| P17 | 4 | Dua klik bayar bersamaan bisa meminta halaman Midtrans dua kali untuk order yang sama | done | `fix(staff): findings of an independent review` | `TestPayAfterAnotherRequestOpenedThePage`; ditemukan test konkurensi di bawah beban |
| A13 | 4 | Review independen A3 dan A4: 15 temuan (terberat: tanggal seri yang sudah dibayar bisa hilang, batas booking belum dibayar terkunci oleh seri) | done | `fix(series): findings of an independent review` | `internal/booking/review_test.go` (satu tes per temuan), E2E `series.spec.ts` |
| P18 | 1 | Setiap jalan migrasi menahan satu koneksi database selamanya | done | `feat(auth): sign in with Google when configured` | `TestMigrationsRevertCompletely` memeriksa pool kosong; sebelumnya macet pada migrasi ke-20 |
| A14 | 4 | Review independen A5–A7: 15 temuan (terberat: akun Google titipan bertahan setelah reset kata sandi) | done | `fix(security): findings of an independent review` | `TestResetEndsForeignWaysIn`, `TestSquattedAddress`, `TestSignInDuringAChange`, `TestCancelWhileAnotherDateIsPaid`, `TestCodesOutOfUseDoNotGetInTheWay`; diskon yang ditanggung Temu.in per usaha masuk A11 |
| A15 | 4 | Review independen A8–A11: 13 temuan (terberat: kode promo Temu.in bisa dijadikan uang tanpa batas lewat pembatalan terlambat) | done | `fix(ledger): findings of an independent review` | `TestDiscountsCannotBeFarmed`, `TestPayoutWaitsUntilTheBookingIsClosed`, `TestChargebackAfterAPartialRefund`, `TestLedgerMigration` (turun dan naik lagi dengan pencairan), `TestNewKeysForBankAccounts`, `TestWhatsAppAnswerGetsLost`; E2E `embed.spec.ts` |
| S8 | 1 | Rate limit bisa dilewati lewat IPv6: tiap alamat dalam satu /64 dihitung sendiri, dan klien IPv6 di balik Docker bisa memalsukan X-Forwarded-For | done | `feat(deploy): production stack with TLS, backups, monitoring and a rehearsal` | `TestClientIsANetworkWithIPv6`; Nginx produksi menimpa header, diuji di `deploy/rehearse.sh` |
| P19 | 1 | Refund atau chargeback untuk pembayaran ganda membatalkan booking yang sah lewat pembayaran lain (ditemukan review) | done | `fix(payment): findings of the review of the ledger and the deployment` | `TestReturningADuplicateKeepsTheBooking` |
| A16 | 4 | Review independen buku besar, produksi, dan runbook: 14 temuan (4 berat: P19, deploy gagal menghentikan API lama, restore pada versi lama, refund ganda setelah restore) | done | `fix(payment): findings of the review of the ledger and the deployment` | `TestLedgerMigrationAgreesWithTheCode`, `TestMigrateOnANewerSchema`, `TestPaymentsAreCheckedAgainAfterARestore`, `TestWriteOnlyKey`; `deploy/rehearse.sh` dengan migrasi baru, image hilang, dan ganti kata sandi |
| W6 | 1 | Salinan offline masih terbaca bila tab ditutup saat keluar; halaman offline kadang tidak membuka aplikasi lagi; akun Google tidak bisa dihapus | done | `fix(payment): findings of the review of the ledger and the deployment` | E2E `offline.spec.ts` 24 dari 24; `session.test.tsx`, `account.test.tsx` |
| C13 | 3 | Alamat bantuan di aplikasi dan email; halaman privasi dan ketentuan mencakup Google, WhatsApp, saldo, salinan offline, dan backup; pesan dihapus setelah setahun | done | `feat(web): support contact and complete privacy and terms pages` | `auth_test.go` (retensi), `provider_test.go` (Reply-To), `config_test.go` |
| X1 | 5 | Audit akhir: teks panjang melebarkan halaman di ponsel, kepala tabel terpotong, jumlah uang patah, WhatsApp di halaman "Email", berkas titik dijawab HTML | done | `fix(web): findings of the final audit` | `e2e/tests/injection.spec.ts` (teks jahat di setiap kolom, semua halaman, email); 300 permintaan dengan orang yang salah dan 16 serangan HTTP ditolak |
| X2 | 5 | Audit akhir: clone baru hanya dengan README, gerbang dan test browser tiga kali berturut-turut, klaim "selesai" dibandingkan dengan kode | done | `docs: final report` | commit `1c753be`: 3 × gerbang lengkap dan 3 × 91 test browser tanpa kegagalan; setiap test, berkas, dan commit yang disebut di sini ada |
