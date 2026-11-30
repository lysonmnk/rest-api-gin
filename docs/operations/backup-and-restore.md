# Gin Books — Production Backup & Restore Operations Guide

Dokumen ini menjelaskan prosedur operasional resmi untuk pencadangan (*backup*), verifikasi integritas, dan pemulihan (*restore*) data **PostgreSQL** serta **lampiran PDF** pada deployment Gin Books.

> **Cakupan:** Dokumen ini mencakup prosedur backup, verifikasi integritas paket backup, dan restore terisolasi ke **database baru** serta **direktori staging terpisah**. Pengembalian versi rilis aplikasi (*application/release rollback*) berada di luar cakupan dokumen ini.

---

## A. Backup

### 1. Data yang Dicadangkan
1. **Database PostgreSQL:** Service `db` (`postgres:16-alpine`, database `${DB_NAME:-gin_books_db}` di volume `pgdata`) di-stream dalam format custom `pg_dump -Fc` ke berkas sementara dan dipublikasikan sebagai `postgres.dump` tanpa buffer penuh RAM.
2. **Lampiran File PDF:** Persistent volume `pdf_uploads` yang ter-mount ke `/app/uploads/pdfs` pada service `app` (`UPLOAD_DIR=/app/uploads/pdfs`), di-stream dari container melalui `tar -czf -` menjadi `pdfs.tar.gz` tanpa mengubah file asli di volume.
3. **Verifikasi & Metadata Paket:** `SHA256SUMS` dan `manifest.json` dengan skema ketat (*allowlist* 9 field wajib: `backup_id`, `created_at_utc`, `database_name`, `postgres_version`, `pdf_source`, `artifacts`, `sha256`, `git_commit`, `consistent_pause_used`) — menolak key sensitif maupun nilai berpola kredensial/DSN (`password`, `secret`, `token`, `private_key`, `postgres://`, `password=`, dll.).

### 2. Lokasi Penyimpanan, Identifikasi Unik & Permissions
- Lokasi default keluaran lokal: `./backups/gin-books-backup-YYYYMMDD-HHMMSS-ffffff-<8hex>/` (dapat diubah melalui `--output-dir` atau `--backup-id`).
- Identifikasi default memakai stempel waktu UTC berpresisi mikrodetik dan akhiran acak 8 karakter hex agar panggilan beruntun tidak bertabrakan pada jendela 1 detik.
- Proses menggunakan berkas kunci eksklusif (`.lock-<backup_id>`) dan direktori staging sementara (`.tmp-<backup_id>-...`), menolak menimpa direktori final yang sudah ada, dan mempublikasikan paket secara atomik.
  - *Catatan batas kunci:* Jika proses `backup.py` dimatikan paksa (`SIGKILL` / mati daya mendadak), berkas `.lock-<backup_id>` tertinggal dan mencegah penggunaan `--backup-id` identik sampai operator memastikan tidak ada proses backup aktif lalu menghapus lock tersebut.
- Direktori `backups/` dan berkas di dalamnya diberi permission `0700`/`0600` pada host POSIX dan diabaikan oleh `.gitignore` dan `.dockerignore`.
- **Perbedaan Platform (Linux/macOS vs Windows):**
  - Pada Linux/macOS gunakan `python3 scripts/...`; pada Windows PowerShell/CMD gunakan `python scripts/...`.
  - Pada Windows NTFS, `os.chmod` POSIX (`0700`/`0600`) tidak mengatur Windows ACL secara penuh; operator Windows wajib mengamankan folder `backups/` dan `restore-staging/` melalui NTFS ACL / hak akses akun sistem.

### 3. Production vs Development Compose (`--compose-file`)
- **Production (`docker-compose.yml`, default):** Stack production memakai network `backend` internal + `caddy:2-alpine` (`proxy`). Seluruh perintah skrip memakai `--compose-file docker-compose.yml` secara default.
- **Development Lokal / Latihan Terisolasi (`docker-compose.dev.yml`):** Saat menjalankan backup/restore drill pada stack dev lokal, tambahkan flag `--compose-file docker-compose.dev.yml` (dan sesuaikan `--db-user` / `--db-name` bila berbeda dari default):
  ```bash
  # Linux/macOS
  python3 scripts/backup.py --compose-file docker-compose.dev.yml --output-dir ./backups --pause-app
  python3 scripts/restore_db.py --compose-file docker-compose.dev.yml \
    --backup-dir ./backups/<BACKUP_ID> --target-db gin_books_dev_restore_1
  ```

### 4. Cara Menjalankan Backup & Konsistensi (`--pause-app`)
- **Mode online standar (tanpa menghentikan aplikasi):**
  ```bash
  python3 scripts/backup.py --output-dir ./backups
  ```
  - Ketika `--pause-app` tidak digunakan, `backup.py` mencetak **peringatan (`WARNING`) ke stderr** bahwa unggah atau hapus PDF bersamaan oleh pengguna/admin dapat menghasilkan referensi `books.pdf_file` di PostgreSQL yang tidak sinkron 1:1 dengan isi volume PDF pada saat backup. Mode ini **tidak menjamin konsistensi lintas-resource**.
- **Mode konsistensi ketat (`--pause-app`, direkomendasikan untuk jendela pemeliharaan):**
  ```bash
  python3 scripts/backup.py --output-dir ./backups --pause-app
  ```
  - Hanya jika container `app` awalnya sedang berjalan, skrip menghentikannya sementara selama pengambilan `pg_dump` dan arsip PDF lalu menyalakannya kembali dalam blok `finally`. Jika container awalnya mati, skrip **tidak** menyalakannya secara diam-diam.
  - **Application write quiescence vs. Global database write quiescence:** Menghentikan container `app` melalui `--pause-app` hanya menghentikan operasi tulis dari instance aplikasi Gin (*application write quiescence*) selama snapshot berlangsung. Langkah ini **tidak** menghentikan klien PostgreSQL eksternal langsung, sesi admin `psql`, container lain, sidecar, atau proses latar belakang lain yang memiliki kredensial dan akses jaringan ke PostgreSQL (*global database write quiescence*). Oleh karena itu, `--pause-app` saja belum menjamin penghentian tulis database secara global; bila diperlukan snapshot terkoordinasi penuh, operator harus memastikan tidak ada writer database atau penyimpanan PDF lain yang aktif selama jendela backup.
  - *Batasan pemulihan layanan:* Apabila backup gagal dan restart `app` juga gagal, skrip keluar dengan kode bukan nol serta melaporkan kedua kegagalan tanpa menyembunyikan galat awal; paket backup tidak boleh dianggap selesai operasional jika pemulihan service `app` gagal.

### 5. Verifikasi Integritas, Batas Arsip & Model Ancaman
Verifikasi paket backup sebelum arsip disimpan atau dipakai restore:
```bash
python3 scripts/verify_backup.py --backup-dir ./backups/<BACKUP_ID>
```
Pemeriksaan yang dijalankan:
1. **Kelengkapan Paket Ketat:** Akar direktori backup harus berisi tepat 4 berkas biasa (`postgres.dump`, `pdfs.tar.gz`, `SHA256SUMS`, `manifest.json`) — berkas tambahan tak terdaftar, symlink, subdirektori, duplikat entri checksum/manifest, serta nama berkas tidak aman otomatis ditolak.
2. **Validasi Skema Manifest & Bebas Kredensial:** Memeriksa seluruh 9 field skema dan menolak field tak dikenal maupun pola rahasia/DSN.
3. **Batas Resource Arsip (Anti Tar-Bomb):** Batas default hingga dapat dikonfigurasi lewat CLI pada `backup.py`, `verify_backup.py`, dan `restore_pdf.py` (karena aplikasi membatasi unggahan PDF hingga **15 MB** per file, default 32 MiB/file memberi ruang aman tanpa mengizinkan dekompresi tak terbatas):
   - `--max-compressed-bytes` (default `536870912` = 512 MiB)
   - `--max-members` (default `10000` entri)
   - `--max-file-bytes` (default `33554432` = 32 MiB per berkas)
   - `--max-total-bytes` (default `1073741824` = 1 GiB total terdekompresi)
   Contoh menyesuaikan batas saat volume PDF sah melebihi default:
   ```bash
   python3 scripts/verify_backup.py --backup-dir ./backups/<BACKUP_ID> \
     --max-compressed-bytes 1073741824 --max-total-bytes 2147483648
   ```
4. **Model Ancaman SHA-256 & Penyimpanan Eksternal:**
   - Checksum SHA-256 mendeteksi **korupsi tidak disengaja, pemotongan berkas, atau ketidakcocokan antar-berkas**.
   - Tanpa tanda tangan kriptografis eksternal yang terlindungi kuncinya, SHA-256 **tidak mencegah pemalsuan berbahaya** bila penyerang memiliki akses tulis untuk mengubah artefak sekaligus menulis ulang `SHA256SUMS` dan `manifest.json`.
   - **Enkripsi at-rest, manajemen kunci, rotasi, dan pengiriman salinan *off-site*** merupakan **tanggung jawab operasional eksternal administrator sistem** (mis. KMS / GPG / age / bucket terenkripsi dengan akses terbatas); skrip ini tidak mengirimkan data ke penyedia cloud mana pun dan tidak menanamkan kunci enkripsi.

---

## B. Restore

> **Prinsip Wajib:** Prosedur restore **tidak pernah menimpa** database production yang berjalan maupun volume `pdf_uploads` aktif. Restore selalu diarahkan ke **database baru** dan **direktori staging terpisah** untuk diverifikasi sebelum *cutover* manual.

### 1. Verifikasi Paket Backup Terlebih Dahulu
```bash
python3 scripts/verify_backup.py --backup-dir ./backups/<BACKUP_ID>
```

### 2. Restore PostgreSQL ke Database Baru
```bash
python3 scripts/restore_db.py \
  --backup-dir ./backups/<BACKUP_ID> \
  --target-db gin_books_restore_20261130
```
(Untuk stack development lokal tambahkan `--compose-file docker-compose.dev.yml`).
Skrip ini memverifikasi paket backup secara ketat, memastikan `--target-db` **belum ada** di PostgreSQL, membuat database baru, men-stream `postgres.dump` ke `pg_restore --no-owner --no-privileges --exit-on-error` (tanpa buffer RAM penuh), serta memeriksa jumlah tabel inti (`users`, `books`, `loans`) dan barisnya. Skrip **tidak pernah** menjalankan `DROP DATABASE`.

#### Penanganan Kegagalan Parsial `pg_restore` (PENTING)
Apabila `CREATE DATABASE` berhasil membuat database staging baru, lalu `pg_restore --exit-on-error` gagal di tengah proses:
- `restore_db.py` berhenti dengan kode keluar `1` (`DATABASE RESTORE FAILED`), **tidak pernah menyentuh database production**, dan **tidak otomatis menghapus** database baru tersebut agar bukti diagnostik tidak hilang.
- Database staging `--target-db` tersebut mungkin berada dalam kondisi terisi sebagian (*partially populated*). Ini adalah **kegagalan staging terisolasi**, bukan kegagalan atau kerusakan database production.

**Prosedur Pemulihan Manual Operator (Jika Cleanup Diperlukan):**
1. **Catat nama persis `--target-db`** dari perintah `restore_db.py` yang gagal (mis. `gin_books_restore_20261130`) dan simpan log stderr kegagalan `pg_restore` sebelum membersihkan apa pun.
2. **Verifikasi nama DB aktif aplikasi/production** di `.env` (`DB_NAME`) dan pastikan `--target-db` **bukan** database production (`gin_books_db`).
3. **Pastikan tidak ada koneksi aktif** ke database staging gagal tersebut:
   ```bash
   docker compose -f docker-compose.yml exec -T db psql -U "${DB_USER:-postgres}" -d postgres \
     -c "SELECT pid, datname, usename, application_name, state FROM pg_stat_activity WHERE datname = 'gin_books_restore_20261130';"
   ```
4. **Hanya setelah verifikasi independen dan otorisasi operator**, hapus **hanya** database staging yang gagal tersebut (jangan pernah menghapus database production):
   ```bash
   docker compose -f docker-compose.yml exec -T db psql -U "${DB_USER:-postgres}" -d postgres \
     -v ON_ERROR_STOP=1 -c 'DROP DATABASE "gin_books_restore_20261130";'
   ```
   Setelah itu perbaiki sumber galat (mis. kecocokan versi PostgreSQL / paket backup) dan ulangi `restore_db.py` dengan nama database staging baru.

### 3. Restore Lampiran PDF ke Direktori Staging Terpisah
```bash
python3 scripts/restore_pdf.py \
  --backup-dir ./backups/<BACKUP_ID> \
  --staging-dir ./restore-staging/<BACKUP_ID>-pdfs
```
Skrip ini:
1. Menolak direktori staging yang sama dengan, berada di dalam, merupakan induk (*ancestor*), atau merujuk melalui *symlink* ke `/app/uploads/pdfs` maupun `UPLOAD_DIR` aktif.
2. Menolak direktori staging yang sudah ada dan tidak kosong, atau merupakan symlink.
3. Memvalidasi struktur arsip dan batas resource (`--max-compressed-bytes`, `--max-members`, `--max-file-bytes`, `--max-total-bytes`) **sebelum** membuat direktori staging baru.
4. Menolak path traversal (`..`), path absolut (`/`), drive Windows (`C:`), backslash (`\`), *symlink*, *hard link*, file khusus/FIFO/device, entri *sparse*, path ternormalisasi ganda, serta ketidaksesuaian ukuran payload saat streaming ekstraksi.
5. Jika ekstraksi gagal setelah direktori staging baru dibuat, hanya direktori baru milik operasi saat ini yang dibersihkan (direktori kosong pra-ekstraksi tidak ikut dihapus).

### 4. Pemeriksaan Konsistensi DB & PDF Sebelum Cutover Manual
Setelah DB baru dan staging PDF selesai dipulihkan:
```bash
docker compose -f docker-compose.yml exec -T db psql -U "${DB_USER:-postgres}" -d gin_books_restore_20261130 \
  -c "SELECT id, title, pdf_file, pdf_size FROM books WHERE pdf_file IS NOT NULL AND pdf_file <> '';"
ls -la ./restore-staging/<BACKUP_ID>-pdfs
```
Pastikan setiap nilai `pdf_file` di DB hasil restore cocok dengan berkas di staging sebelum melakukan *cutover* manual di jendela pemeliharaan sambil mempertahankan snapshot volume lama.

---

## C. Important Restrictions & Operational Hygiene

- **JANGAN pernah menggunakan `docker compose down -v`** secara rutin karena `-v` menghapus volume `pgdata`, `pdf_uploads`, dan `caddy_data`.
- **JANGAN pernah meng-commit** `backups/`, `restore-staging/`, `*.dump`, `SHA256SUMS`, atau `.env` ke Git (dilindungi oleh `.gitignore` dan `.dockerignore`).
- **JANGAN menimpa** database production atau volume `pdf_uploads` aktif saat restore; lakukan latihan pemulihan berkala pada lingkungan staging terisolasi.
