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

`internal/fakemidtrans` dipakai langsung oleh test Go dan dijalankan oleh `cmd/fakes` di stack pengembangan, bersama Google dan WhatsApp tiruan. Binary itu hanya ada di stage Docker `dev-tools`.

## F3. Satu Nginx, bukan dua

Stack lama memiliki reverse proxy di depan Nginx milik frontend yang juga meneruskan `/api`. Pengembangan cukup dengan Nginx frontend; reverse proxy TLS untuk produksi dibuat di O2.

## Email: isi selalu dirender di aplikasi

Template dinamis SendGrid (`SENDGRID_*_TEMPLATE_ID`) dihapus. Dengan dua penyedia email, template di SendGrid menjadi sumber isi kedua yang pasti berbeda. Click tracking dimatikan karena akan menulis ulang tautan yang memuat token reset dan verifikasi.

## B1-B7, P1-P4 dikerjakan dalam satu commit

Semuanya memakai model data yang sama (instan waktu, hold, percobaan pembayaran, refund). Memecahnya berarti menulis kode sementara yang langsung dibuang.

## B1. Cache slot Redis dihapus

Slot kini bergantung pada booking dan jam sekarang, jadi cache 5 menit akan menawarkan slot yang sudah terisi. Perhitungannya tiga query berindeks; diukur ulang di T4. Grid slot (durasi + buffer) hanya bergantung pada pengaturan penyedia sehingga tidak bergeser saat orang lain memesan.

## B2/B3. Status `payment_failed` diganti

Pembayaran yang ditolak tidak mengakhiri hold: pelanggan masih bisa mencoba lagi sampai hold habis, lalu booking menjadi `expired`. Slot bebas paling lambat 30 menit setelah booking dibuat. Baris lama `payment_failed` dimigrasikan ke `expired`.

## B3. Uang yang datang terlambat

Booking `expired` dihidupkan lagi bila slotnya masih bebas dan belum lewat. Booking yang **dibatalkan oleh orang** tidak dihidupkan walaupun slotnya bebas: pembayarannya dikembalikan penuh, karena pembayaran tidak boleh membatalkan keputusan pelanggan atau penyedia. Ini penyempitan dari aturan di brief.

## B6. Batas hold per pelanggan

Satu akun paling banyak memegang tiga booking yang belum dibayar, agar kalender penyedia tidak bisa diblokir gratis.

## P2. Refund selalu 0% atau 100%, syarat dikunci saat booking

Batas waktu pembatalan disalin ke booking saat dibuat, sehingga penyedia tidak bisa mengubah hak pelanggan belakangan. Refund diminta sebesar sisa yang belum dikembalikan dan memakai `refund_key` yang sama pada setiap percobaan. Sebelum meminta admin mentransfer manual, sistem memeriksa dulu apakah gateway sebenarnya sudah mengembalikan uangnya.

## P4. Webhook hanya petunjuk

`transaction_status` tidak ikut ditandatangani Midtrans, jadi isi webhook tidak dipercaya. Setelah tanda tangan sah, status dibaca dari status API. Webhook, halaman kembali, tombol bayar, job kedaluwarsa, dan rekonsiliasi memakai satu fungsi yang sama (`payment.Service.Sync`).

## Booking tidak lagi dikonfirmasi manual

Endpoint `POST /bookings/{id}/confirm` dihapus: booking gratis langsung dikonfirmasi dan booking berbayar dikonfirmasi oleh pembayaran, jadi endpoint itu tidak pernah bisa berhasil. Booking terkonfirmasi yang tidak ditutup penyedia selesai otomatis 24 jam setelah berakhir agar pelanggan bisa memberi ulasan.

## Kode error stabil

Semua error berbentuk `{"error": pesan, "code": kode, "details"?}`. Error tak terduga selalu `internal` tanpa detail; penyebabnya ada di log bersama request ID.

## S2. Sesi dibaca dari database pada setiap permintaan

Access token hanya memuat ID pengguna dan ID sesi. Role, verifikasi, dan penangguhan dibaca dari PostgreSQL per permintaan (satu query primary key), sehingga logout, penangguhan, dan perubahan role langsung berlaku. Blacklist token di Redis dihapus. Semua pengguna perlu masuk ulang sekali setelah migrasi 000010 karena token lama tidak punya sesi.

## S3. Batas login

Per alamat 50 percobaan per 15 menit (longgar karena operator seluler memakai CGNAT), per akun-dan-alamat 10 per 15 menit, per akun dari semua alamat 100 per jam. Login berhasil menghapus hitungan akun. Batas umum 300 permintaan per menit per alamat; webhook Midtrans dan health check dikecualikan.

## S6. Akun dengan email yang sama selain huruf besar-kecil digabung

Migrasi memilih akun yang terverifikasi (lalu yang tertua) dan memindahkan booking, pembayaran, ulasan, favorit, profil penyedia, dan audit ke sana. Pemilik kotak surat yang sama dianggap orang yang sama. Penggabungan tidak dapat dibalik oleh migrasi turun.

## P2. Uang mengikuti yang benar-benar diterima

`payments.received_amount` mencatat jumlah dari gateway dan menjadi dasar refund. Refund yang dibuat lewat dashboard Midtrans mengurangi atau menutup refund yang masih antre. Pembayaran kartu yang belum settle dibatalkan (void) karena belum bisa direfund. Admin dapat menutup refund manual yang ternyata tidak terutang (`dismissed`).

## Migrasi yang sudah di-push tidak diedit

Koreksi untuk 000008 ditaruh di 000009, sama seperti aturan untuk 000001-000005.

## Urutan: backend fase 3 dulu, lalu satu kali membangun ulang frontend

W2-W4, U1, dan C1-C11 menyentuh layar yang sama. Membuat W2-W4 pada stack lama berarti membuangnya beberapa jam kemudian. Karena itu backend C3-C12 dikerjakan lebih dulu per bagian, lalu frontend dibangun ulang sekali di atas Tailwind 4, TanStack Query 5, MSW 2, dan design system. Item baru dianggap `done` setelah UI-nya ada.

## U1/C1. Frontend dibangun ulang, bukan dimigrasi satu per satu

React 19, React Router 7, Vite 8, Tailwind 4, TanStack Query 5, dan MSW 2 masuk bersama pembangunan ulang semua layar, karena hampir tidak ada layar lama yang tersisa. ESLint tetap 9 karena `eslint-plugin-jsx-a11y` belum mendukung 10. TypeScript tetap 5.9 (keadaan sekarang: lihat V1). Axios, framer-motion, dan react-toastify dihapus.

## W4. MSW tidak lagi ada di browser

MSW hanya dipakai test. Ini lebih kuat daripada "opt-in": aplikasi yang dibangun tidak punya cara untuk menyembunyikan backend yang rusak.

## C1. Identitas: kalender dinding Indonesia

> Diganti oleh nota rangkap tiga: lembar putih untuk pelanggan, merah muda untuk usaha, kuning untuk administrasi. Alasan, warna, huruf, dan gerakannya ada di `DESIGN.md`.

Lembar putih, tinta biru-hitam, angka besar, dan merah untuk hari Minggu, libur, serta tindakan yang merusak. Pilihan pengguna ditandai lingkaran kuning seperti pena di kalender. Tema terang, gelap, dan mengikuti sistem. Warna grafik diperiksa untuk buta warna.

## C6. Satu akun, satu usaha

UI menganggap satu akun memiliki satu usaha. Akun lama yang punya dua profil tetap memiliki keduanya, tetapi dasbor membuka yang pertama. Constraint unik tidak ditambahkan karena akan menggagalkan migrasi pada data seperti itu.

## C7. Akses admin dicatat sebelum tindakan

Baris audit ditulis sebelum tindakan dijalankan. Tindakan yang gagal tetap tercatat; tindakan yang berhasil tanpa catatan tidak mungkin terjadi.

## C9. versitygw sebagai penyimpanan S3 lokal

Kecil, tanpa status, dan memakai folder biasa. Aplikasi hanya memakai operasi S3 dasar, jadi AWS S3, Cloudflare R2, atau MinIO bekerja dengan pengaturan yang sama. Foto dibaca lewat API dengan cache panjang sehingga bucket tetap privat.

## C11. Penghapusan akun menganonimkan, bukan menghapus uang

Booking, pembayaran, dan refund disimpan tanpa nama, email, telepon, dan catatan. Ulasan tetap tampil tanpa nama. Akun dengan janji temu atau refund yang masih berjalan tidak bisa dihapus dulu.

## C7. Penyedia yang ditangguhkan

Booking yang sudah terkonfirmasi tetap berlaku. Hold yang dibayar setelah penangguhan tetap dikonfirmasi karena pelanggan sudah dijanjikan slotnya. Pembayaran yang datang setelah hold habis untuk penyedia yang tidak lagi bisa dibooking dikembalikan.

## U2. Pemindai rahasia dijalankan sebagai image

Action gitleaks memerlukan lisensi untuk organisasi. Image yang sama dipin dengan digest. `.gitleaksignore` hanya berisi dua fingerprint nilai uji karangan di riwayat lama.

## O2. Image Nginx berbasis Debian

Varian Alpine resmi membawa paket lama dengan kerentanan CRITICAL. Varian Debian (`trixie`) bersih, berjalan sebagai pengguna biasa, dan hanya menulis ke `/tmp`.

## T2. Test HTTP di setiap package

Gerbang coverage dihitung per package dari test-nya sendiri: 80% untuk auth, availability, booking, dan payment, 60% untuk yang lain. Hanya package bantu test yang dikecualikan.

## A1. Staf

- Usaha satu orang punya satu staf **tanpa nama** dan tampil dengan nama usahanya. Nama wajib begitu ada orang kedua, karena pelanggan memilih berdasarkan nama. Migrasi tidak menebak nama dari akun pemilik, supaya nama pribadi tidak mendadak publik.
- Perlindungan tumpang tindih kini per orang. Semua booking satu usaha tetap antre pada kunci usaha yang sama: lebih sederhana, dan tidak pernah buntu.
- "Siapa saja" memberi janji temu kepada orang yang paling sedikit jadwalnya hari itu.
- Pindah jadwal tetap dengan orang yang sama. Jika orang itu sudah pergi, siapa pun yang mengerjakan layanan itu.
- Orang yang dinonaktifkan tetap menjalankan janji temunya. Orang yang masih punya janji temu tidak bisa dihapus; serahkan dulu.
- Pembayaran terlambat hanya menghidupkan booking bila orangnya masih aktif dan slotnya bebas. Tidak ada penggantian orang diam-diam.
- Migrasi turun menyimpan staf di tabel samping. Janji temu yang bersamaan tetap ada dan ditandai `overlap_exempt`; janji temu baru tidak boleh menumpuk, juga yang dihidupkan pembayaran terlambat (dijaga trigger). Jam kerja yang diubah selama versi lama aktif hanya dipakai bila usaha itu punya satu orang; untuk tim, jam masing-masing dikembalikan.
- Kembali ke versi sebelum migrasi 000007 tidak mungkin lagi setelah dua orang punya janji temu bersamaan: skema itu melarangnya.
- Skrip turun dan blok pemulihan di 000012 diperbaiki setelah di-push karena belum pernah dipakai di mana pun; hasil migrasi naiknya sama persis. Perubahan skema barunya ada di 000014.
- Orang yang dipilih pelanggan tidak pernah diganti diam-diam: bila orang itu pergi di tengah alur, pelanggan memilih waktu lagi.

## A2. LISTEN/NOTIFY, bukan Redis

Trigger PostgreSQL mengirim kabar saat transaksi selesai, jadi tidak ada jalur kode yang bisa lupa, dan setiap replika menerimanya. Kabar tidak berisi data; halaman bertanya lagi ke endpoint biasa. Koneksi khusus ini tidak bekerja lewat PgBouncer mode transaksi. Halaman yang tidak mendapat stream (batas 60 per alamat) bertanya setiap 30 detik.

## A3. Daftar tunggu

- Tawaran adalah booking `pending` sungguhan dengan `is_offer`, jadi slotnya dilindungi constraint yang sama dan berakhir lewat job yang sama. Menerima tawaran berbayar memberi hold penuh 30 menit untuk membayar.
- Waktu yang kosong ditawarkan segera setelah pembatalan, pemindahan, atau hold yang habis. Job setiap 30 detik menemukan sisanya, misalnya jam buka yang ditambah.
- Tawaran antara pukul 21.00 dan 08.00 (jam penyedia) berlaku sampai pukul 08.00, supaya tidak ada yang kehilangan giliran saat tidur. Akibatnya slot itu ditahan semalaman.
- Tawaran yang tidak dijawab mengakhiri antrean orang itu. Ia bisa masuk lagi. Maksimal lima daftar tunggu aktif per pelanggan.
- Tawaran selalu berakhir sebelum batas pemberitahuan minimum usaha; yang tersisa kurang dari 10 menit tidak ditawarkan. Hold biasa pun berakhir paling lambat saat janji temu mulai (minimal 5 menit).
- Antrean baru berakhir ketika pelanggan benar-benar punya janji temu. Selama ia sedang membayar waktu lain di hari itu, gilirannya dilewati, bukan dihapus.
- Usaha yang membatalkan boleh sekaligus menutup waktunya (bawaan di layar: ya), supaya daftar tunggu tidak ditawari waktu yang tidak bisa dilayani. Menarik kembali sebuah tawaran selalu menutup waktunya, dan pelanggan tetap di tempatnya.
- Nomor telepon baru terlihat oleh usaha setelah tawaran diterima.

## A4. Booking berulang

- Setiap janji temu dalam seri adalah booking sendiri dengan pembayaran, syarat, dan refund sendiri. Tidak ada satu pembayaran untuk banyak booking, jadi jalur uang yang sudah teruji tidak berubah.
- Pelanggan membayar yang pertama sekarang. Setelah itu yang berikutnya ditahan sampai batas pembatalan gratisnya, tetapi paling cepat 72 jam dan paling lambat 24 jam sebelum mulai. Email pengingat dikirim dua hari sebelum batas bayar.
- Karena waktu ditahan tanpa dibayar, pemilik usaha harus mengaktifkannya dulu (bawaan: mati).
- Satu percobaan bayar berlaku paling lama 24 jam; setelah itu pelanggan bisa mencoba lagi selama waktunya masih ditahan.
- Memindah atau membatalkan "ini dan berikutnya" berlaku untuk semua atau tidak sama sekali. Tanggal yang bentrok disebutkan satu per satu.
- Janji temu yang ditahan dengan batas bayar sendiri tidak dihitung dalam batas tiga booking belum dibayar; seri yang belum dibayar sama sekali dihitung satu.
- Bila pelanggan membatalkan yang sudah dibayar sampai tidak ada lagi yang terbayar dalam seri, sisanya hanya ditahan 30 menit lagi. Kalau tidak, satu pembayaran yang dikembalikan bisa mengunci kalender berbulan-bulan. Pembatalan oleh usaha tidak berakibat begitu.
- Pembayaran pertama yang terlambat diketahui menghidupkan juga tanggal berikutnya yang masih kosong; email hanya menyebut tanggal yang benar-benar ditahan.
- Selama usaha ditangguhkan, tidak ada pengingat bayar dan tidak ada percobaan bayar baru. Janji temu yang belum dibayar habis dengan sendirinya.

## A5. Kode promo

- `bookings.price` tetap jumlah yang dibayar pelanggan; diskonnya dicatat terpisah. Refund dan bukti bayar tidak perlu tahu soal promo; diskon yang ditanggung Temu.in dicatat di buku besar (A11).
- Kode usaha ditanggung usaha itu. Kode Temu.in berlaku di semua usaha dan ditanggung Temu.in. Bila namanya sama, kode usaha yang dipakai.
- Pemakaian dihitung dari booking yang masih menahan waktu, jadi booking yang batal tepat waktu atau kedaluwarsa mengembalikan jatahnya. Yang batal terlambat tetap terhitung: usaha menerima harganya, juga diskon dari Temu.in.
- Kode Temu.in adalah uang Temu.in, dan usaha menentukan harganya sendiri. Karena itu kode Temu.in wajib punya batas total dan diskon tertinggi, tidak berlaku untuk pemilik yang membooking usahanya sendiri, dan booking gratis yang dibatalkan tidak diganti. Kerja sama antara usaha dan pelanggan palsu tetap mungkin, sebatas jumlah itu; periksa sebelum mencairkan. Pembayaran terlambat tidak menghidupkan booking bila jatah kodenya sudah dipakai orang lain; uangnya dikembalikan.
- Besar diskon tidak bisa diubah setelah dibuat; batas dan tanggalnya bisa.
- Dalam booking berulang, kode berlaku untuk janji temu pertama saja. Kode yang membuat janji temu pertama gratis ditolak di sana: tanpa pembayaran, kalender tidak boleh ditahan berminggu-minggu.
- Paling banyak 100 kode aktif per usaha. Kode usaha yang mati tidak menghalangi kode Temu.in dengan nama yang sama.

## A6. Kalender

- Satu alamat untuk janji temu sendiri dan satu untuk usaha sendiri. Yang disimpan hanya hash-nya, jadi alamat tampil sekali; membuat yang baru mematikan yang lama. Ganti atau reset kata sandi dan penangguhan akun juga mematikannya.
- Alamatnya adalah rahasianya, maka log nginx untuk jalur itu dimatikan dan log backend hanya mencatat pola rutenya.
- Berkas .ics tidak memakai `METHOD`: ini bukan undangan antara penyelenggara dan tamu. UID yang sama dengan `SEQUENCE` lebih tinggi memperbarui janji temu yang sudah ada di kalender.
- Kalender usaha tidak memuat booking yang belum dibayar, karena banyak yang batal sendiri. Kalender pelanggan memuatnya sebagai tentatif.

## A7. Keamanan akun

- TOTP (RFC 6238) ditulis sendiri sekitar 30 baris dengan pustaka standar dan diuji dengan nilai dari RFC. Setiap kode hanya berlaku sekali, juga bila dua permintaan datang bersamaan.
- Rahasianya dienkripsi dengan `DATA_ENCRYPTION_KEY`, terpisah dari `JWT_SECRET`, sehingga salinan basis data saja tidak cukup. Kunci bisa diganti dengan `DATA_ENCRYPTION_KEY_PREVIOUS`.
- Di luar development, admin tanpa verifikasi dua langkah diperlakukan sebagai pengguna biasa. Itu diputuskan di satu tempat (saat token diperiksa), jadi tidak ada jalur admin yang terlewat.
- Mengaktifkan, mematikan, dan membuat kode pemulihan baru meminta kata sandi lagi: orang di depan ponsel yang terbuka tidak bisa mengunci pemiliknya. Reset kata sandi lewat email tidak mematikan verifikasi dua langkah pada alamat yang sudah terbukti; pada alamat yang belum pernah diverifikasi, semua pengaturan pendaftar pertamanya dibuang.
- Batas tebakan kode dihitung per akun dan baru setelah kata sandinya benar, supaya orang asing tidak bisa menghabiskan jatah pemilik akun.
- Admin lain bisa mematikannya untuk orang yang kehilangan segalanya; tercatat di log audit dan diberitahukan lewat email.
- Masuk dengan Google memakai alur kode OpenID Connect di server dengan PKCE; browser tidak pernah memegang token Google. Token ID datang langsung dari Google lewat TLS, jadi tanda tangannya tidak diperiksa (OpenID Connect Core 3.1.3.7), tetapi penerbit, penerima, masa berlaku, dan nonce diperiksa.
- Akun dikenali dari ID tetap Google (`sub`), bukan dari email. Email yang sudah punya akun hanya dihubungkan otomatis bila Google sendiri mengelola kotak suratnya (`@gmail.com` atau domain organisasi); selain itu pemiliknya masuk dengan kata sandi lalu menghubungkannya sendiri.
- Bila akun lama dengan email itu belum pernah diverifikasi, kata sandi, sesi, dan token lamanya dibuang: bisa jadi orang lain yang mendaftarkannya.
- Verifikasi dua langkah tetap diminta setelah Google.
- Menghubungkan Google meminta kata sandi lagi, dan reset kata sandi melepas akun Google yang terhubung: tautan itu membuka akun selamanya, jadi pencuri tidak boleh bisa menitipkannya.
- Sesi baru diperiksa ulang di dalam transaksinya, sehingga kata sandi baru, penangguhan, atau verifikasi dua langkah yang aktif saat proses masuk berjalan tidak terlewat.

## A8. WhatsApp

- Hanya pengingat janji temu untuk pelanggan, dan hanya setelah ia menyetujuinya di pengaturan. Persetujuan dicatat dengan tanggal dan berlaku untuk satu nomor: mengganti nomor membatalkannya, kecuali disetujui lagi saat itu juga.
- Baris outbox terpisah dari emailnya, dengan worker sendiri, jadi gangguan di satu pihak tidak menahan yang lain. Di aplikasi pesan itu tetap tampil sekali.
- Nomor tujuan dan persetujuan dibaca saat pengiriman, bukan saat antre.
- Kepemilikan nomor tidak dibuktikan dengan kode, karena itu perlu template lain dan biaya per pesan. Isi pesan karena itu dibatasi pada layanan, usaha, dan waktu, tanpa nama pelanggan; tautan dan deretan angka dibuang dari kedua nama supaya tidak bisa dipakai untuk penipuan.
- Bila jawaban Meta tidak sampai, pesan dianggap terkirim dan tidak diulang: setiap pesan ditagih, dan emailnya tetap terkirim.
- `GET /api/features` memberi tahu aplikasi apa yang dikonfigurasi (Google, WhatsApp); sisanya disembunyikan.

## A9. Aplikasi yang bisa dipasang

- Service worker ditulis tangan dan hanya punya satu tugas: menampilkan halaman offline. Aplikasinya sendiri tidak disimpan, jadi versi baru selalu langsung tampil dan tidak ada cache basi.
- Halaman offline berdiri sendiri (HTML, CSS, dan JS kecil) dan membaca salinan 20 janji temu berikutnya dari Cache Storage. Salinan itu dihapus saat keluar, saat sesi berakhir, dan saat akun dihapus.
- Tawaran memasang ada di pengaturan akun, bukan sebagai pop-up.

## A10. Widget

- `/embed/:slug` satu-satunya jalur yang boleh dibingkai situs lain, diatur di nginx; alamat lain di bawah `/embed/` tidak menampilkan aplikasi biasa. Halaman itu tidak pernah memulihkan sesi, dan semua tautannya membuka tab baru.
- Widget menampilkan layanan dan waktu kosong; booking diselesaikan di Temu.in. Cookie sesi (`SameSite=Strict`) memang tidak terkirim di dalam bingkai, dan orang tidak boleh terbiasa mengetik kata sandi di dalam situs lain.

## A11. Buku besar

- Buku besar dihitung dari keadaan, bukan dari peristiwa: untuk satu booking dihitung berapa yang seharusnya milik usaha (pembayaran, refund, biaya, diskon Temu.in), lalu hanya selisihnya yang ditambahkan. Refund yang dipangkas, dibatalkan admin, atau dibuat di dasbor Midtrans ikut benar tanpa jalur khusus, dan memanggilnya dua kali tidak mengubah apa pun.
- Entri tidak bisa diubah atau dihapus; database menolaknya lewat trigger. Koreksi adalah entri baru.
- Persentase biaya dikunci per booking saat pertama kali menghasilkan uang. Perubahan tarif tidak menyentuh booking lama, juga saat refund. Pembulatan ke bawah, menguntungkan usaha. Biaya Midtrans sendiri tidak dihitung di sini.
- Saldo bisa dicairkan setelah bookingnya ditutup (selesai, tidak datang, atau batal), yaitu paling lambat sehari setelah janji temu. Selama usaha masih bisa membatalkan dan mengembalikan uang pelanggan, uangnya tidak dicairkan. Saldo negatif (chargeback setelah pencairan) dipotong dari booking berikutnya.
- Chargeback penuh dicatat sebesar sisa yang belum dikembalikan. Chargeback sebagian tidak disebutkan jumlahnya oleh Midtrans, jadi hanya dicatat sebagai galat untuk diperiksa orang.
- Transfer yang dikembalikan bank bisa dicatat; uangnya kembali ke saldo.
- Migrasi turun menyimpan buku besar di tabel `rollback_*`, dan migrasi naik berikutnya mengambilnya kembali: apa yang sudah dibayarkan tidak tercatat di tempat lain. Skrip 000022 diubah setelah di-push karena belum pernah dipakai di mana pun.
- Rekening dan rahasia autentikator ditulis ulang dengan kunci terbaru oleh job, supaya kunci lama bisa dibuang.
- Pencairan mengurangi saldo begitu dibuat, di bawah kunci baris usaha, jadi tidak bisa dibayar dua kali. Rekening disalin ke pencairan; mengubah rekening sesudahnya tidak mengalihkan transfer yang sudah berjalan.
- Hanya pemilik yang bisa mengubah rekening, dengan kata sandinya, dan ia menerima email. Nomornya dienkripsi dan hanya terlihat oleh admin selama transfernya belum dilakukan.
- Akun dengan saldo, utang, atau pencairan terbuka tidak bisa dihapus.
- Unduhan CSV pendapatan berisi entri buku besar, jadi bulan yang sudah diunduh tidak berubah.

## O1. Metrics dan galat

- Angka bisnis (booking, pembayaran, antrean) dibaca dari database saat Prometheus bertanya, jadi tidak hilang saat restart. Setiap replika melaporkan angka yang sama: ambil maksimum, bukan jumlah.
- Galat aplikasi web dikirim ke API kita, lalu ke Sentry. CSP tetap `connect-src 'self'`, tidak ada skrip pihak ketiga di browser, dan data pribadi disaring di satu tempat.
- Aturan alert punya test sendiri (`promtool test rules`): instalasi yang sehat tidak boleh membunyikan apa pun.

## O2. Produksi

- Nginx mengakhiri TLS di container yang sama dengan aplikasi web. Pengaturannya ada di dalam image, jadi rollback juga mengembalikan pengaturan versi itu.
- Nginx terluar menimpa `X-Forwarded-For`. Docker menampilkan klien IPv6 sebagai gateway jaringannya sendiri bila jaringan itu tidak punya IPv6, dan alamat itu dipercaya API: tanpa penimpaan, klien bisa memilih alamatnya sendiri dan lolos dari rate limit.
- Rate limit menghitung klien IPv6 per /64, karena satu pelanggan memiliki seluruhnya.
- Dua replika API diganti satu generasi sekaligus oleh `deploy/temu`: yang baru harus sehat sebelum yang lama berhenti. Compose sendiri tidak bisa melakukannya.
- Skema tidak ikut mundur saat rollback. API menerima skema yang lebih baru dan menolak yang tertinggal; `migrate` versi lama membiarkan skema yang lebih baru.
- Role database aplikasi dibuat dan diberi kata sandi oleh `deploy/temu`, bukan oleh skrip awal PostgreSQL, supaya mengganti kata sandi cukup di `deploy/.env`.
- Restore memeriksa semua pembayaran 120 hari terakhir ke Midtrans: baris yang dipulihkan bisa menyebut lunas untuk uang yang sudah kembali.
- Tanpa Traefik, Caddy, atau Ansible: satu server, satu berkas Compose, satu skrip.

## O3. Rilis

Image dibangun ke registry di dalam job, dipindai di sana, lalu disalin ke ghcr.io, jadi yang terbit persis yang dipindai. Hanya `linux/amd64`. Tag yang sudah ada tidak pernah ditimpa.

## O4. Backup

- `pg_dump` harian, dienkripsi dengan age ke kunci publik. Server dan penyimpanannya tidak bisa membaca backup lama. Program kecil sendiri, bukan skrip shell, supaya enkripsi yang gagal di tengah tidak menghasilkan berkas yang tampak utuh.
- Tidak ada pengarsipan WAL: kehilangan paling banyak satu hari, dan pembayarannya bisa ditemukan kembali di Midtrans. Untuk satu VPS, pemulihan yang sederhana lebih berharga daripada RPO beberapa menit. Tinjau lagi bila jumlah booking sudah besar.

## V1. Versi stabil terbaru, Desember 2026

Semua dinaikkan ke versi stabil terbaru, diperiksa ke registry masing-masing, bukan dari ingatan. Yang tidak sekadar ikut naik:

- **PostgreSQL 18, bukan 19.** 19 baru rilis pertamanya (19.0). Dari 16 ke 18 dilakukan sekarang karena belum ada rilis dan belum ada data produksi. Setelah ada data, versi mayor berikutnya perlu backup, database baru, lalu restore.
- Image PostgreSQL 18 menyimpan data di `/var/lib/postgresql/18/docker`, jadi volume dipasang di `/var/lib/postgresql`. Bila volume itu masih berisi data versi lama, image menolak berjalan dan tidak membuat database kosong diam-diam. Stack pengembangan memakai volume baru yang diberi nama menurut versinya.
- **Nginx 1.30, bukan 1.31.** Angka genap adalah jalur stabil dan hanya menerima perbaikan; 1.31 jalur pengembangan. Dependabot tidak mengusulkan 1.31.
- **Redis 8.** Hanya menghitung rate limit, jadi tidak ada data yang dipindahkan.
- **ESLint tetap 9**: `eslint-plugin-jsx-a11y` 6.10.2, versi terbarunya, hanya mendukung sampai 9.
- **TypeScript di `frontend/` tetap 5.9**: `openapi-typescript` hanya mendukung 5, dan `typescript-eslint` belum mendukung 7. `e2e/` tidak memakai keduanya dan sudah di 7.
