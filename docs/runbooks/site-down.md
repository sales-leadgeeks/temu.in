# Situs mati atau lambat

Alert: `SiteDown`, `ManyErrors`, `Slow`, `ReplicaDown`, `JobStopped`, `DiskAlmostFull`, `MemoryAlmostFull`, `CertificateEnds`, `RedisDown`, `DatabaseConnectionsUsedUp`, `MonitoringBlind`.

## 1. Lihat apa yang mati

```bash
deploy/temu status
```

```bash
deploy/temu compose logs --since 15m backend | grep -E '"level":"(ERROR|WARN)"' | tail -n 50
```

`/api/health/ready` menjawab 503 bila PostgreSQL tidak terjangkau, dan 200 dengan `degraded` bila hanya Redis yang mati (rate limit lalu dihitung per container; tidak ada yang perlu dikejar).

## 2. Baru saja memperbarui?

```bash
deploy/temu rollback
```

## 3. Container tidak berjalan

```bash
deploy/temu deploy
```

Perintah ini memasang ulang versi yang sama dengan pengaturan sekarang, tanpa menghapus data.

## 4. Disk penuh

PostgreSQL berhenti menulis bila disk penuh. Lihat pemakaian, lalu buang image yang tidak dipakai. Versi yang berjalan tidak ikut terhapus, tetapi **versi sebelumnya ikut**; `rollback` lalu harus mengunduhnya lagi.

```bash
df -h / && docker system df
```

```bash
docker image prune --all --force --filter until=240h
```

Database lama dari sebuah restore bernama `temu_in_before_*`. Hapus bila sudah tidak diperlukan:

```bash
deploy/temu compose exec -T postgres psql -U postgres -c "SELECT datname, pg_size_pretty(pg_database_size(datname)) FROM pg_database ORDER BY pg_database_size(datname) DESC"
```

## 5. Lambat

Query yang lebih lama dari setengah detik ada di log PostgreSQL, tanpa nilainya:

```bash
deploy/temu compose logs --since 1h postgres | grep 'duration:' | tail -n 20
```

Yang sedang berjalan sekarang:

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c "SELECT pid, now() - query_start AS berjalan, wait_event_type, left(query, 80) AS query FROM pg_stat_activity WHERE state <> 'idle' AND datname = 'temu_in' ORDER BY query_start"
```

Banyak permintaan dari satu alamat? Log Nginx dimulai dengan alamatnya. Blokir di firewall penyedia server.

```bash
deploy/temu compose logs --since 10m --no-log-prefix web | cut -d' ' -f1 | sort | uniq -c | sort -rn | head
```

## 6. Sertifikat

`deploy/temu status` menampilkan penerbit dan tanggal berakhirnya. Coba perbarui dan baca alasannya bila gagal; biasanya DNS berubah atau port 80 tertutup.

```bash
deploy/temu compose exec certificate certbot renew --config-dir /certs --work-dir /tmp --logs-dir /tmp --webroot --webroot-path /acme
```

```bash
deploy/temu compose exec web nginx -c /etc/nginx/production.conf -s reload
```

## 7. Migrasi gagal di tengah

`deploy/temu` berhenti dengan `Dirty database version N`. API yang berjalan tetap melayani, tetapi tidak mau dimulai ulang. Setiap migrasi berjalan di satu transaksi, jadi biasanya tidak ada yang berubah. Baca galatnya di keluaran `deploy`, lalu periksa sendiri bahwa perubahan migrasi N memang tidak ada (berkasnya di `backend/internal/database/migrations`):

```bash
deploy/temu compose exec -T postgres psql -U postgres temu_in -c 'SELECT version, dirty FROM schema_migrations' -c '\d'
```

Bila memang tidak ada, kembalikan catatannya ke versi sebelumnya (di sini dari 24 ke 23):

```sql
UPDATE schema_migrations SET version = 23, dirty = FALSE WHERE version = 24 AND dirty;
```

Perbaiki data yang membuat migrasinya gagal sebelum mencoba lagi, atau tetap di versi lama. Bila sebagian perubahannya ada, pulihkan backup yang dibuat tepat sebelum pembaruan.
