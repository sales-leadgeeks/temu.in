# Keputusan

Keputusan yang tidak tercakup dalam brief, dua atau tiga baris per keputusan.

## F1. Toolchain Go 1.27.5, bukan 1.27.1

Standard library 1.27.1 memiliki advisory yang terjangkau (`net/http`, `encoding/json`, `crypto/x509`) dan baru diperbaiki sampai 1.27.5. CI memakai versi dari `go.mod`, jadi tanpa kenaikan ini `govulncheck` tetap merah. Perubahan hanya patch.

## F1. React Router 7 dan Zod 4 dimajukan dari fase 2

`npm audit` kini menandai `react-router` 6 dan `zod` 3 sebagai high tanpa perbaikan di major lama. Keduanya dinaikkan di F1 karena CI tidak bisa hijau tanpanya. `.trivyignore` dihapus karena semua entrinya sudah tidak berlaku.
