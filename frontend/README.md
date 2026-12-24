# Frontend Temu.in

SPA React 19 dan TypeScript: Vite, React Router, TanStack Query, Tailwind CSS, Radix, React Hook Form dengan Zod, dan i18next. Cara menjalankannya ada di [README utama](../README.md).

| Folder | Isi |
|---|---|
| `src/app` | rute, tata letak, dan penjaga akses |
| `src/api` | klien API; `schema.ts` dibuat dari spesifikasi OpenAPI, jangan diedit |
| `src/features` | layar per bagian: booking, penyedia, admin, akun |
| `src/components` | komponen bersama; `ui/` adalah design system |
| `src/lib` | sesi, format tanggal dan rupiah, tema, bahasa |
| `src/locales` | semua teks, Indonesia dan Inggris |
| `nginx` | konfigurasi image produksi |

Beberapa aturan:

- Access token hanya ada di memori. Sesi dipulihkan dengan cookie refresh saat halaman dibuka.
- Setiap teks ada di kedua berkas `src/locales`. `npm run lint` gagal bila ada kunci yang hilang, tidak dipakai, atau kode error API tanpa teks.
- Warna, huruf, dan jarak berasal dari token di `src/styles/index.css`, bukan nilai lepas di komponen.
- Status booking dan pembayaran selalu dari server, tidak pernah disimpulkan dari alamat halaman.
