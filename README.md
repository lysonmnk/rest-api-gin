# Gin Books — Katalog Perpustakaan, PDF Reader & Sirkulasi Peminjaman

Aplikasi web dan REST API manajemen perpustakaan modern dibangun dengan **Go**, **Gin Web Framework**, **GORM**, dan **PostgreSQL**.

## Fitur Utama
- **Autentikasi & RBAC:** Login/Registrasi dengan Bcrypt, Gin Session Cookie (`HttpOnly`, `SameSite=Lax`, `Secure` wajib pada production), JWT HS256 berversi (`token_version` untuk revokasi logout instan), serta pemisahan hak akses **Admin/Administrator** vs **Member (`Mahasiswa` / `User`)**.
- **Katalog & Statistik:** CRUD buku, pencarian multi-kolom, filter kategori/bookmark/stok menipis, sortir, paginasi opsional (`?page=&limit=`), agregasi statistik SQL, dan ekspor CSV aman dari formula injection.
- **Lampiran PDF (Streaming):** Upload PDF hingga 15 MB melalui streaming disk tanpa buffer RAM berlebih, validasi signature `%PDF-`, pratinjau reader & unduh PDF, serta pembersihan file otomatis.
- **Sirkulasi Peminjaman (`Loan`):** Pinjam & kembalikan buku dalam DB transaction atomik (anti race-condition), batas kuota pinjaman aktif per pengguna (`5` buku), penanda keterlambatan (`is_overdue`), serta proteksi penghapusan buku yang memiliki riwayat pinjaman (`409 Conflict`).
- **Antarmuka Web Modular & Lanyard 3D:** UI editorial Obsidian gelap responsif (Desktop & Mobile `390x844`), aset CSS/JS terpisah dengan Three.js self-hosted (`Content-Security-Policy` ketat), serta kartu identitas **Lanyard 3D** dengan sinkronisasi profil & foto avatar ke backend.

## Struktur Proyek
```
config/        # Konfigurasi env, validasi secret release & pool PostgreSQL
models/        # Entitas Book, User, Loan beserta FK, NOT NULL & CHECK constraints
repository/    # Akses DB, query SQL terparameterisasi, transaksi atomik
services/      # Aturan bisnis (LoanService, BookService, PDF streaming)
handlers/      # Adapter HTTP Gin (AuthHandler, BookHandler, LoanHandler)
middleware/    # AuthRequired (DB + token_version), AdminRequired, RateLimit, CORS, CSP
migrations/    # Audit data, AutoMigrate, backfill aman, bootstrap Admin CLI/env
static/        # CSS/JS modular, vendor Three.js lokal, ikon & PWA manifest
templates/     # login.html & books.html
```

## Instalasi & Pembuatan Secret

1. Pastikan **Go 1.27+** dan **PostgreSQL 16+** terpasang, lalu unduh dependency:
   ```bash
   go mod download
   ```
2. Hasilkan secret acak minimal 32 byte untuk `JWT_SECRET` dan `SESSION_SECRET` menggunakan generator kriptografis:
   - **Linux / macOS (OpenSSL):**
     ```bash
     openssl rand -hex 32
     ```
   - **Windows PowerShell (.NET CSPRNG):**
     ```powershell
     $bytes = New-Object byte[] 32
     [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
     [Convert]::ToBase64String($bytes)
     ```
   Jangan menggunakan kembali secret yang sama antara development dan production, serta jangan pernah menuliskan secret asli ke Git atau `.env.example`.

## Environment Variables

| Variabel | Wajib di Production (`GIN_MODE=release`) | Keterangan |
| :--- | :--- | :--- |
| `GIN_MODE` | Ya (`release`) | `debug` untuk dev lokal, `release` untuk production. |
| `JWT_SECRET` | **Ya** (min 32 byte, bukan placeholder) | Secret penanda tangan JWT HS256; tidak dicetak ke log/response. |
| `SESSION_SECRET` | **Ya** (min 32 byte, bukan placeholder) | Secret enkripsi cookie store `gin_books_session`. |
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_NAME`, `DB_SSLMODE` | Ya | Parameter koneksi PostgreSQL (`DB_PORT` default `5433` di Go, `5432` di Docker). |
| `DB_PASSWORD` | **Ya** (tanpa fallback) | Password database PostgreSQL; startup gagal bila kosong di release. |
| `COOKIE_SECURE` | Ya (`true` default di release) | Di mode `release` default `true` dan menolak `false`. |
| `ALLOWED_ORIGINS` | **Ya** (eksplisit HTTPS origin) | Daftar origin frontend yang diizinkan CORS (pisahkan koma, wajib `https://...` di production). |
| `TRUSTED_PROXIES` | **Ya** (saat di balik proxy) | Daftar CIDR reverse proxy tepercaya (`172.30.0.10/32` pada `docker-compose.yml`). |
| `APP_DOMAIN`, `ACME_EMAIL` | **Ya** (Docker production) | Domain publik aplikasi dan email ACME untuk terminasi TLS Caddy pada reverse proxy. |
| `APP_IMAGE` | **Ya** (Docker production) | Referensi image rilis eksplisit (`gin-books-api:<VERSION>-<GIT_SHA>` untuk traceability konvensi atau `<repo>@sha256:<digest>` untuk identitas immutable berbasis konten; bukan `:latest`). |
| `COMPOSE_PROJECT_NAME` | Opsional (override) | Override nama proyek Compose. Default bawaan sudah ditetapkan literal: `gin-books` (`docker-compose.yml`) dan `gin-books-dev` (`docker-compose.dev.yml`). Jangan diaktifkan di `.env` saat menjalankan stack development agar isolasi proyek tidak tertimpa. |
| `SEED_ADMIN_USERNAME`, `SEED_ADMIN_PASSWORD` | Opsional (bootstrap awal) | Kredensial eksplisit pembuatan akun Admin pertama di production. |

## Development Environment (Lokal)

Untuk pengembangan lokal (`GIN_MODE=debug` / default):
- `JWT_SECRET` dan `SESSION_SECRET` akan dibuat acak sementara di memori bila belum diset (khusus dev/test).
- `COOKIE_SECURE` default `false` agar dapat diuji pada `http://localhost:8080`.
- Pada DB lokal kosong di luar `GIN_MODE=release`, migrasi otomatis membuat 2 akun contoh **khusus development** (`admin` / `admin123` dan `lyson` / `password123`). **Kredensial ini tidak pernah dibuat pada `GIN_MODE=release`.**
- Untuk menjalankan stack Docker khusus development (nama proyek default `gin-books-dev`, HTTP localhost & PostgreSQL terikat loopback `127.0.0.1:5432` saja, terpisah dari production `gin-books`; biarkan `COMPOSE_PROJECT_NAME` tidak aktif di `.env` lokal):
  ```bash
  docker compose -f docker-compose.dev.yml up -d --build
  ```

```bash
go run .
```

## Production Environment & Docker Compose (HTTPS Reverse Proxy)

### Arsitektur Deployment Production
`docker-compose.yml` memisahkan jaringan dan paparan port secara ketat:
- **`proxy` (`caddy:2-alpine`):** Satu-satunya service yang terpapar ke host publik pada port `80` (redirect HTTP->HTTPS) dan `443` (terminasi TLS/HTTPS), meneruskan request ke `app:8080` melalui subnet `edge` (`172.30.0.10/32`) dengan `X-Forwarded-Proto` dan `X-Forwarded-For` serta mempertahankan security headers aplikasi Gin.
- **`app` (`gin-books-api`, `GIN_MODE=release`):** Hanya mengekspos port `8080` secara internal (`expose`), mempercayai `TRUSTED_PROXIES=172.30.0.10/32`, mewajibkan `COOKIE_SECURE=true`, dan memvalidasi origin melalui `ALLOWED_ORIGINS` eksplisit.
- **`db` (`postgres:16-alpine`):** Berada sepenuhnya di jaringan internal terisolasi (`backend`, `internal: true`) tanpa port host yang dipublikasikan.

### Prasyarat DNS, TLS & Environment
1. Arahkan DNS record `A` / `AAAA` untuk `APP_DOMAIN` ke IP publik server tujuan dan pastikan firewall hanya membuka port `80` dan `443` (port `5432` dan `8080` tidak dibuka ke publik).
2. Salin template konfigurasi dan isi seluruh variabel wajib (`APP_IMAGE=gin-books-api:<VERSION>-<GIT_SHA>` atau digest `@sha256:...`, `DB_PASSWORD`, `JWT_SECRET`, `SESSION_SECRET`, `APP_DOMAIN`, `ACME_EMAIL`, `ALLOWED_ORIGINS=https://<APP_DOMAIN>`, `TRUSTED_PROXIES=172.30.0.10/32`). Biarkan `COMPOSE_PROJECT_NAME` tetap terkomentar kecuali memang perlu override nama proyek default (`gin-books` untuk production, `gin-books-dev` untuk development):
   ```bash
   cp .env.example .env
   ```
   *(File `.env` dan `.env.*` diabaikan oleh `.gitignore` dan `.dockerignore` agar tidak masuk ke Git maupun Docker build context).*
   Jika memakai sertifikat TLS kustom (non-ACME), sesuaikan direktif `tls` pada `deploy/caddy/Caddyfile` dan mount berkas sertifikat secara read-only.

### Membangun Image Rilis Immutable & Menjalankan Deployment
Prosedur lengkap rilis production, verifikasi pasca-deployment, rollback aplikasi, dan pengamanan data persisten tersedia pada [docs/runbooks/release-rollback.md](docs/runbooks/release-rollback.md).

`docker-compose.yml` **tidak** melakukan rebuild otomatis (`build: .`) di production dan mewajibkan `APP_IMAGE` eksplisit agar tag rilis sebelumnya tetap tersimpan dan tidak tertimpa secara diam-diam.

- **Bangun image rilis immutable dengan metadata versi (`VERSION`, `GIT_COMMIT`, `BUILD_TIME`):**
  ```bash
  VERSION="v1.0.0"
  GIT_COMMIT="$(git rev-parse --short=12 HEAD)"
  BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  APP_IMAGE="gin-books-api:${VERSION}-${GIT_COMMIT}"

  docker build \
    --build-arg "VERSION=${VERSION}" \
    --build-arg "GIT_COMMIT=${GIT_COMMIT}" \
    --build-arg "BUILD_TIME=${BUILD_TIME}" \
    -t "${APP_IMAGE}" .
  ```
  *(Jangan gunakan tag mutable seperti `:latest` sebagai referensi rilis production. Tag berbasis versi+Git SHA seperti `v1.0.0-<git-sha>` memberi traceability secara konvensi, tetapi secara teknis masih dapat ditimpa dan bukan immutable secara struktural; untuk identitas image berbasis konten yang immutable secara struktural, gunakan referensi digest registry `<image>@sha256:<digest>` — `APP_IMAGE` pada `docker-compose.yml` mendukung keduanya.)*
- **Mulai deployment production dengan `APP_IMAGE` eksplisit di `.env`:**
  ```bash
  docker compose up -d
  ```
  `docker-compose.yml` menolak start apabila `APP_IMAGE`, `DB_PASSWORD`, `JWT_SECRET`, `SESSION_SECRET`, `ALLOWED_ORIGINS`, `APP_DOMAIN`, atau `ACME_EMAIL` belum terisi, serta menetapkan nama proyek default `gin-books` (terpisah dari `gin-books-dev` pada `docker-compose.dev.yml`, dan tetap mendukung override native via `COMPOSE_PROJECT_NAME` atau `-p` bila diperlukan) agar volume persisten (`pgdata`, `pdf_uploads`, `caddy_data`, `caddy_config`) konsisten lintas direktori checkout.
- **Verifikasi status container, versi rilis, & endpoint kesehatan:**
  ```bash
  docker compose ps
  curl -fsS "https://${APP_DOMAIN}/version"
  curl -fsS "https://${APP_DOMAIN}/health"
  ```
- **Periksa log proxy dan aplikasi:**
  ```bash
  docker compose logs -f proxy app
  ```
- **Hentikan stack dengan aman (mempertahankan volume `pgdata`, `pdf_uploads`, `caddy_data`):**
  ```bash
  docker compose down
  ```
  Jangan menambahkan flag `-v` karena akan menghapus volume data persisten.

## Backup & Restore Operasional

Panduan lengkap pencadangan, verifikasi integritas SHA-256, dan pemulihan aman ke database baru / direktori staging tersedia pada [docs/operations/backup-and-restore.md](docs/operations/backup-and-restore.md).

```bash
# Buat paket backup konsisten PostgreSQL (-Fc) + PDF storage
# Default ID otomatis: gin-books-backup-YYYYMMDD-HHMMSS-ffffff-<8hex>
python3 scripts/backup.py --output-dir ./backups --pause-app

# Verifikasi integritas checksum, manifest, dan keamanan arsip (ganti <BACKUP_ID> dengan nama folder backup)
python3 scripts/verify_backup.py --backup-dir ./backups/<BACKUP_ID>

# Restore aman ke database BARU dan staging PDF terpisah (tidak menimpa data production)
python3 scripts/restore_db.py --backup-dir ./backups/<BACKUP_ID> --target-db gin_books_restore_<TIMESTAMP>
python3 scripts/restore_pdf.py --backup-dir ./backups/<BACKUP_ID> --staging-dir ./restore-staging/<BACKUP_ID>-pdfs
```

## Admin Bootstrap di Production

Pada `GIN_MODE=release`, default Admin seed **dinonaktifkan sepenuhnya**. Untuk membuat akun Administrator pertama pada database production yang masih kosong atau eksisting tanpa menimpa akun lain:

- **Opsi A — Subcommand CLI Khusus (direkomendasikan):**
  ```bash
  SEED_ADMIN_USERNAME="admin_prod" SEED_ADMIN_PASSWORD="<password-kuat-min-12-karakter>" ./gin-books-api bootstrap-admin
  ```
- **Opsi B — Saat Migrasi Awal Container:**
  Set `SEED_ADMIN_USERNAME` dan `SEED_ADMIN_PASSWORD` (minimal 12 karakter, maksimal 72 byte, bukan password bawaan) melalui environment/secret manager pada startup pertama.

## Catatan Keamanan
- Selalu putar (rotate) secret segera jika file `.env` atau kredensial terpapar.
- `COOKIE_SECURE=true` melindungi cookie dari penyadapan HTTP biasa, tetapi **bukan pengganti perlindungan CSRF** (implementasi CSRF middleware disiapkan terpisah).

## Pengujian
```bash
# Jalankan unit, race, dan config test
go test -race -count=1 ./...

# Sertakan integration test PostgreSQL nyata pada database uji terisolasi
TEST_DB_DSN="host=localhost user=postgres password=<test_password> dbname=gin_books_test port=5433 sslmode=disable" go test -race -count=1 ./...

go vet ./...
go build ./...
```
