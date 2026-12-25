# Akun admin diambil alih

## 1. Keluarkan sekarang

Admin lain: **Admin → Pengguna**, cari akunnya, **Tangguhkan**. Semua sesinya berakhir pada permintaan berikutnya.

Tidak ada admin lain, lewat server (ganti alamat emailnya):

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -v ON_ERROR_STOP=1 -v email=admin@temu.in <<'SQL'
BEGIN;
UPDATE users SET suspended_at = now(), suspension_reason = 'akun diambil alih' WHERE email = :'email';
UPDATE sessions SET revoked_at = now(), revoked_reason = 'suspended' WHERE revoked_at IS NULL AND user_id = (SELECT id FROM users WHERE email = :'email');
COMMIT;
SQL
```

## 2. Apa yang dilakukannya?

Setiap tindakan admin tercatat, juga pembukaan data pribadi dan rekening:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -v email=admin@temu.in <<'SQL'
SELECT a.created_at, a.action, a.target, a.details FROM admin_audits a JOIN users u ON u.id = a.actor_id
WHERE u.email = :'email' AND a.created_at > now() - interval '7 days' ORDER BY a.id;
SELECT created_at, last_used_at, ip, user_agent FROM sessions WHERE user_id = (SELECT id FROM users WHERE email = :'email') ORDER BY created_at DESC LIMIT 20;
SQL
```

Periksa khususnya `payout.*` (transfer yang ditandai lunas), `refund.*`, perubahan peran pengguna, kode promo Temu.in, dan persetujuan penyedia. Hentikan pencairan sampai selesai.

Admin baru yang tidak Anda kenal:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "SELECT id, email, created_at, two_factor_at, suspended_at FROM users WHERE role = 'admin' AND deleted_at IS NULL"
```

## 3. Pulihkan

1. Pemilik akun mengganti kata sandi lewat **Lupa kata sandi**. Kata sandi emailnya dulu, bila itu jalan masuknya.
2. Atur ulang autentikatornya (bagian berikut).
3. Pulihkan akunnya di **Admin → Pengguna**, atau `UPDATE users SET suspended_at = NULL, suspension_reason = '' WHERE email = '…'`.

Bila penyusup mungkin punya akses ke server, ganti semua rahasia dan akhiri semua sesi:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "UPDATE sessions SET revoked_at = now(), revoked_reason = 'security' WHERE revoked_at IS NULL"
```

Kebocoran data pribadi wajib diberitahukan kepada pemilik data dan lembaga yang berwenang paling lambat 3 × 24 jam (UU 27/2022 pasal 46). Hubungi penasihat hukum Anda.

## Admin kehilangan autentikator

Pakai kode pemulihan. Bila itu juga hilang, admin lain mengatur ulang di **Admin → Pengguna**. Bila ia satu-satunya admin, pastikan dulu dengan telepon bahwa permintaan itu darinya, lalu:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -v ON_ERROR_STOP=1 -v email=admin@temu.in <<'SQL'
BEGIN;
DELETE FROM recovery_codes WHERE user_id = (SELECT id FROM users WHERE email = :'email');
DELETE FROM two_factor_secrets WHERE user_id = (SELECT id FROM users WHERE email = :'email');
UPDATE users SET two_factor_at = NULL WHERE email = :'email';
UPDATE sessions SET revoked_at = now(), revoked_reason = 'security' WHERE revoked_at IS NULL AND user_id = (SELECT id FROM users WHERE email = :'email');
COMMIT;
SQL
```

Saat masuk berikutnya ia harus memasang autentikator baru. Buat admin kedua supaya ini tidak perlu lagi.
