# Gin Books — Production Release & Rollback Runbook

> **Operational Status Notice:** This runbook is aligned with the verified static repository configuration (`Dockerfile`, `docker-compose.yml`, `.env.example`, `deploy/caddy/Caddyfile`, `main.go`, `migrations/migrate.go`, and `scripts/*.py`). **Live Docker Engine builds, `docker compose config` execution, live production deployment, live rollback drills, registry digest pulls, and live Docker/PostgreSQL backup-restore drills remain `NOT TESTED`** until executed in a Docker-enabled staging environment.

---

## A. Purpose and Scope

### Purpose
This runbook defines the standardized, repeatable operational procedure for authorized operators to build, identify, deploy, verify, and—when necessary—roll back production releases of the **Gin Books** backend application without destroying persistent PostgreSQL data or uploaded PDF files.

### Systems Covered
All services, networks, and persistent volumes declared in `docker-compose.yml` (default Compose project name: `gin-books`):

| Component | Type | Repository Definition |
|---|---|---|
| `db` | Service (`postgres:16-alpine`) | Internal-only PostgreSQL database (`backend` network, `internal: true`, no published host ports) |
| `app` | Service (`${APP_IMAGE:?...}`) | Gin Books Go HTTP server (`PORT=8080`, `GIN_MODE=release`, internal `expose: "8080"` only, `USER app`) |
| `proxy` | Service (`caddy:2-alpine`) | Public HTTPS reverse proxy (`80:80`, `443:443`, `172.30.0.10` on `edge`, read-only `./deploy/caddy/Caddyfile`) |
| `pgdata` | Persistent Volume | PostgreSQL data directory (`/var/lib/postgresql/data`) |
| `pdf_uploads` | Persistent Volume | Uploaded book PDF storage (`/app/uploads/pdfs`, `UPLOAD_DIR=/app/uploads/pdfs`) |
| `caddy_data`, `caddy_config` | Persistent Volumes | Caddy TLS certificates/ACME state (`/data`) and runtime config (`/config`) |

### Production Environment Assumptions
- Production deployments use **`docker-compose.yml` exclusively** (project name `gin-books`).
- `docker-compose.dev.yml` (project name `gin-books-dev`, `GIN_MODE: debug`, loopback ports, `pgdata_dev`, `pdf_uploads_dev`) is **strictly for local development** and must **never** be used in production procedures.
- Environment configuration is supplied by an operator-managed `.env` file on the production host (created from `.env.example`, never committed to Git or copied into Docker build contexts).
- Application runtime enforces `GIN_MODE=release`, mandatory strong secrets (`JWT_SECRET`, `SESSION_SECRET`, `DB_PASSWORD`), HTTPS `ALLOWED_ORIGINS`, `COOKIE_SECURE=true`, and `TRUSTED_PROXIES=172.30.0.10/32`.

### Operator Responsibilities
- Confirm pre-release test, build, vulnerability, and backup gates before modifying production.
- Record complete release metadata and the last known-good `APP_IMAGE` before deploying.
- Verify post-deployment health (`/health`), release identity (`/version`), logs, HTTPS reachability, and volume integrity.
- Execute rollback promptly on qualifying failure criteria, and **STOP and escalate** if database schema incompatibility or data corruption is suspected.

### Out of Scope
This runbook does **not** cover:
- Provisioning a new Linux host, firewall, DNS provider, or container registry infrastructure.
- CI/CD pipeline automation (no CI/CD release pipeline is configured in this repository).
- Database schema rollback or backward-compatibility verification (deferred to **`04A-R3-R4 — DB Migration Compatibility`**).
- Production database cutover from backup staging (see `docs/operations/backup-and-restore.md` for staging restore procedures).

### Critical Distinction: Application Rollback vs. Database Recovery
- **Application Rollback** reverts only the `app` container image (`APP_IMAGE`) to a previously recorded known-good build while keeping `db`, `pgdata`, and `pdf_uploads` intact. It **does not** undo database migrations or restore database rows.
- **Database / PDF Recovery** restores data from a verified backup artifact into an isolated new database (`scripts/restore_db.py`) and separate staging directory (`scripts/restore_pdf.py`) prior to an explicitly authorized maintenance cutover. Never conflate these two operations.

---

## B. Release Identity and Traceability

Every production release of Gin Books is traced across six linked metadata points:

| Metadata Element | Mechanism / Location | Default / Format |
|---|---|---|
| Application Version | Go linker flag `-X 'main.version=${VERSION}'` (`Dockerfile`, `main.go`) | Default `"dev"`; production e.g. `v1.0.0` |
| Git Commit SHA | Go linker flag `-X 'main.gitCommit=${GIT_COMMIT}'` (`Dockerfile`, `main.go`) | Default `"unknown"`; production e.g. 12-char short SHA |
| Build Timestamp | Go linker flag `-X 'main.buildTime=${BUILD_TIME}'` (`Dockerfile`, `main.go`) | Default `"unknown"`; UTC ISO-8601 `YYYY-MM-DDTHH:MM:SSZ` |
| Docker Image Reference | `APP_IMAGE` in `.env`, required by `docker-compose.yml` (`${APP_IMAGE:?...}`) | `gin-books-api:<VERSION>-<GIT_SHA>` or `<repo>@sha256:<digest>` |
| OCI Image Labels | Runtime stage `LABEL` in `Dockerfile` | `org.opencontainers.image.{title,version,revision,created}` |
| Runtime `/version` & Startup Log | `GET /version` (`main.go`) & `logReleaseMetadata()` | JSON `{"version":"...","gitCommit":"...","buildTime":"..."}`; log `Release metadata: version=... git_commit=... build_time=...` |

### Mandatory Release Record Fields
Before and during every production release, the operator **must** record:
1. Release identifier (e.g., `v1.0.0-<git-sha>`).
2. Exact Git commit SHA (`git rev-parse HEAD` and 12-char short SHA).
3. Exact `APP_IMAGE` value configured in `.env`.
4. Content-addressable image digest (`@sha256:...`), when pushed to a container registry.
5. Deployment date and time (UTC).
6. Operator name / handle.
7. Previous working release identifier and exact previous `APP_IMAGE` (plus digest if available).

### Prohibition on `:latest` and Tag vs. Digest Semantics
> **WARNING:** **Never** use `:latest` (or `:dev`) as a production release identifier. Mutable tags break traceability and make deterministic rollback impossible.

- **Version + Git-SHA Tags (`gin-books-api:v1.0.0-<git-sha>`):** Provide convention-based traceability to a specific version and commit. However, Docker tags are **not structurally immutable**—re-running `docker build -t ...` or pushing the same tag again can technically overwrite the tag pointer.
- **Registry Digest References (`<registry>/<repo>@sha256:<64-hex-digest>`):** Provide **content-addressable, structurally immutable** image identity. `docker-compose.yml` passes `${APP_IMAGE:?...}` verbatim to Docker and supports both tag and digest references. **Prefer a recorded digest whenever an external container registry is used.**

---

## C. Release Prerequisites

Confirm all prerequisites before starting a release:

1. **Production Host Access:** SSH/shell access to the production host with privileges to run `docker` / `docker compose` and read/edit the host's `.env` file (do not run containers as root; the `app` image runs as non-root `USER app`).
2. **Docker Runtime:** Supported Docker Engine and Docker Compose v2 plugin installed and running on the production host.
3. **Production Repository Checkout:** Clean checkout of the target release commit at the repository root containing `docker-compose.yml`, `deploy/caddy/Caddyfile`, `Dockerfile`, and `scripts/`.
4. **Production `.env` Configuration:** Present at repository root (copied from `.env.example`, ignored by `.gitignore` and `.dockerignore`, restricted permissions `0600`). Must contain valid non-placeholder values for all mandatory variables:
   - `APP_IMAGE` (explicit release tag or `@sha256:` digest)
   - `DB_PASSWORD` (strong PostgreSQL password; no default fallback)
   - `JWT_SECRET` (random secret, minimum 32 bytes)
   - `SESSION_SECRET` (random secret, minimum 32 bytes)
   - `ALLOWED_ORIGINS` (explicit `https://<APP_DOMAIN>` origin list; no wildcard `*`)
   - `APP_DOMAIN` (public FQDN pointing to the production host)
   - `ACME_EMAIL` (valid email for Caddy TLS certificate issuance, unless custom TLS is configured in `deploy/caddy/Caddyfile`)
   - Recommended explicit defaults verified: `COOKIE_SECURE=true`, `TRUSTED_PROXIES=172.30.0.10/32`, `DB_USER=postgres`, `DB_NAME=gin_books_db`, `DB_SSLMODE=disable`.
   - Leave `COMPOSE_PROJECT_NAME` commented out in `.env` unless intentionally overriding the literal default `gin-books`.
   - **Never** commit `.env` or paste real secrets into runbooks, logs, or tickets.
5. **External Container Registry Authentication *(External Prerequisite — Optional)*:** If pulling pre-built images from a container registry instead of building locally on a build/production host, registry credentials (`docker login`) must be configured externally. *This repository does not define a registry URL or registry push automation.*
6. **Disk Space:** Sufficient free disk space on the production host for the new Docker image layers and pre-release backup artifacts under `./backups/` (PostgreSQL dump + compressed PDF archive).
7. **Pre-Release Backup Capability:** Python 3 available on the host to run `scripts/backup.py` and `scripts/verify_backup.py`.
8. **Persistent Volumes:** Existing named volumes (`gin-books_pgdata`, `gin-books_pdf_uploads`, `gin-books_caddy_data`, `gin-books_caddy_config`) intact on upgrade deployments.
9. **Network & HTTPS Readiness:** DNS `A`/`AAAA` record for `APP_DOMAIN` resolves to the production host; host firewall exposes only TCP ports `80` and `443` (ports `5432` and `8080` must remain closed to public networks).

---

## D. Pre-Release Checklist

Complete every item before modifying production. Each item indicates whether it is `[Automated]` or `[Operator Confirmation]`.

- [ ] `[Operator Confirmation]` **Target Git branch and release commit confirmed:** Verify the exact commit SHA to release and inspect whether any database model or `migrations/migrate.go` change is included.
- [ ] `[Automated]` **Go test & race suites passed (against isolated test DB only):** `go test -count=1 ./...` and `go test -race -count=1 ./...` using isolated `TEST_DB_DSN` (`gin_books_test`), never production `gin_books_db`.
- [ ] `[Automated]` **Static build, vet, & vulnerability checks passed:** `go mod verify`, `go vet ./...`, `go build ./...`, and `govulncheck ./...`.
- [ ] `[Automated]` **Repository hygiene & backup script tests passed:** `go test -count=1 ./config` and `python3 -m unittest discover -s scripts -v` (`python` on Windows).
- [ ] `[Operator Confirmation]` **Release metadata reviewed:** `VERSION`, `GIT_COMMIT`, and `BUILD_TIME` values are valid, non-empty, and do not leave production defaults (`dev` / `unknown`).
- [ ] `[Operator Confirmation]` **Target `APP_IMAGE` identified:** Unique `gin-books-api:<VERSION>-<GIT_SHA>` tag or `<registry>/<repo>@sha256:<digest>` recorded (never `:latest`).
- [ ] `[Operator Confirmation]` **Production `.env` verified:** All mandatory variables present with strong non-placeholder values; no real secrets exposed in Git; `COMPOSE_PROJECT_NAME` not unintentionally misconfigured.
- [ ] `[Automated]` **Production Compose configuration validated:** `docker compose -f docker-compose.yml config --quiet` succeeds on the host with the target `.env`. *(Runtime execution `NOT TESTED` locally.)*
- [ ] `[Automated + Operator Confirmation]` **Pre-release backup created and verified:** Run `scripts/backup.py` (prefer `--pause-app` during maintenance windows) and `scripts/verify_backup.py`; record the resulting `<BACKUP_ID>`. *(Live Docker/PostgreSQL drill `NOT TESTED` locally.)*
- [ ] `[Operator Confirmation]` **PDF upload storage preservation verified:** Confirm `pdf_uploads` volume exists and no step uses `docker compose down -v` or overwrites `/app/uploads/pdfs`.
- [ ] `[Operator Confirmation]` **Previous working `APP_IMAGE` recorded & rollback prepared:** Previous known-good `APP_IMAGE` (and digest/image ID) recorded in Section M and confirmed present locally or pullable from the external registry.

---

## E. Image Build and Identification

### Dockerfile Build Arguments and Metadata Wiring
`Dockerfile` is a two-stage build (`golang:1.27-alpine` -> `alpine:3.21`) using three build arguments in **both** stages:
- `VERSION` (default `dev`) -> Go `-X 'main.version=${VERSION}'` & OCI label `org.opencontainers.image.version`
- `GIT_COMMIT` (default `unknown`) -> Go `-X 'main.gitCommit=${GIT_COMMIT}'` & OCI label `org.opencontainers.image.revision`
- `BUILD_TIME` (default `unknown`) -> Go `-X 'main.buildTime=${BUILD_TIME}'` & OCI label `org.opencontainers.image.created`
- Fixed OCI label: `org.opencontainers.image.title="gin-books-api"`

### 1. Local Release Image Build
**Execution Context:** Build host or production host | Repository root | POSIX shell (`bash`/`sh`) | User in `docker` group (or `sudo`).

> **WARNING:** Never reuse an existing release tag that is already deployed or kept for rollback. Re-building with an existing tag overwrites the local tag pointer and breaks rollback traceability.

```bash
# Replace <RELEASE_VERSION> with the release semver (e.g., v1.0.0)
VERSION="<RELEASE_VERSION>"
GIT_COMMIT="$(git rev-parse --short=12 HEAD)"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
APP_IMAGE="gin-books-api:${VERSION}-${GIT_COMMIT}"

docker build \
  --build-arg "VERSION=${VERSION}" \
  --build-arg "GIT_COMMIT=${GIT_COMMIT}" \
  --build-arg "BUILD_TIME=${BUILD_TIME}" \
  -t "${APP_IMAGE}" .
```

### 2. Inspect Built Image ID and OCI Labels
**Execution Context:** Same host and shell session after `docker build`.

```bash
docker image inspect "${APP_IMAGE}" \
  --format 'Id={{.Id}} Labels={{json .Config.Labels}}'
```

Verify that:
- `org.opencontainers.image.title` is `"gin-books-api"`
- `org.opencontainers.image.version` matches `${VERSION}`
- `org.opencontainers.image.revision` matches `${GIT_COMMIT}`
- `org.opencontainers.image.created` matches `${BUILD_TIME}`

### 3. External Container Registry Publishing & Digest Capture *(External Prerequisite)*
> **Repository Limitation:** This repository does **not** configure a container registry URL, registry credentials, or CI/CD push workflow. Registry publishing is an **external operational prerequisite** if your production host pulls images instead of building locally.

If your organization uses an external container registry, re-tag using your organization's registry path, push, and capture the immutable digest:

**Execution Context:** Authenticated build host (`docker login` already completed) | POSIX shell.

```bash
# Replace <REGISTRY_REPO> with your organization's actual registry path
REGISTRY_IMAGE="<REGISTRY_REPO>/gin-books-api:${VERSION}-${GIT_COMMIT}"
docker tag "${APP_IMAGE}" "${REGISTRY_IMAGE}"
docker push "${REGISTRY_IMAGE}"

# Capture the immutable content-addressable digest reference
docker image inspect "${REGISTRY_IMAGE}" --format '{{index .RepoDigests 0}}'
```

Record the resulting `<REGISTRY_REPO>/gin-books-api@sha256:<64-hex-digest>` value and use it as `APP_IMAGE` in `.env` whenever a registry is available.

---

## F. Production Deployment Procedure

> **Operational Notice:** Live execution of the Docker Compose commands below has **`NOT TESTED`** status on the audit host (Docker CLI/Engine unavailable). Validate this sequence first in a Docker-enabled staging environment before first production use.

**Execution Context for Steps 1–10:** Production host | Repository root (containing `docker-compose.yml` and `.env`) | POSIX shell (`bash`/`sh`) | Authorized operator with Docker access.

### Step 1 — Confirm Production Environment File
Verify `.env` exists with restricted permissions and `docker-compose.yml` is the active file (never `docker-compose.dev.yml`):

```bash
ls -la docker-compose.yml .env
```

### Step 2 — Record the Currently Running Release Image
Record the current `APP_IMAGE` from `.env` and inspect the currently running `app` container image before making any change:

```bash
grep -E '^APP_IMAGE=' .env
docker compose -f docker-compose.yml ps
docker compose -f docker-compose.yml images app
```

*(If this is an existing deployment, also capture the currently running `/version` output and record it in Section M as the previous known-good release.)*

```bash
# Load APP_DOMAIN safely in a subshell or replace <APP_DOMAIN> explicitly
curl -fsS "https://<APP_DOMAIN>/version"
```

### Step 3 — Create and Verify Pre-Release Backup
Before changing `APP_IMAGE`, take a verified backup using the repository's existing backup scripts (see Section K for full details):

```bash
# Maintenance window (recommended — stops app container during snapshot for application write quiescence)
python3 scripts/backup.py --compose-file docker-compose.yml --output-dir ./backups --pause-app

# Replace <BACKUP_ID> with the backup directory name printed by backup.py
python3 scripts/verify_backup.py --backup-dir "./backups/<BACKUP_ID>"
```

Record `<BACKUP_ID>` in Section M before proceeding.

### Step 4 — Configure the New `APP_IMAGE` in `.env`
Update **only** `APP_IMAGE` in `.env` to the exact target release tag (e.g., `gin-books-api:v1.0.0-<git-sha>`) or preferred registry digest (`<REGISTRY_REPO>/gin-books-api@sha256:<digest>`). Do not alter `DB_PASSWORD`, `DB_NAME`, `JWT_SECRET`, `SESSION_SECRET`, or volume definitions during a routine application release.

### Step 5 — Validate Production Compose Configuration
Verify that `docker-compose.yml` resolves cleanly with `.env` and uses project name `gin-books`, hardcoded `GIN_MODE: release`, and the intended `APP_IMAGE`:

```bash
docker compose -f docker-compose.yml config --quiet
docker compose -f docker-compose.yml config | grep -E '^(name:|    image:|      GIN_MODE:)'
```

Confirm output shows:
- `name: gin-books`
- `image:` for `app` matches the exact target `APP_IMAGE` (not empty, not `:latest`)
- `GIN_MODE: release`

### Step 6 — Retrieve Image from External Registry *(If Applicable)*
Skip this step if the target image was built locally on the host in Section E. If using an external registry:

```bash
docker compose -f docker-compose.yml pull app
```

### Step 7 — Apply the Release Safely
Recreate only the updated service(s) without triggering local rebuilds and without removing volumes:

> **WARNING:** **NEVER** run `docker compose down -v` during deployment or rollback. The `-v` flag permanently deletes `pgdata`, `pdf_uploads`, `caddy_data`, and `caddy_config`.

```bash
docker compose -f docker-compose.yml up -d --no-build
```

Docker Compose preserves `db` (if unchanged), updates `app` to the new `APP_IMAGE`, waits for `app` to satisfy its internal healthcheck (`wget -qO- http://127.0.0.1:8080/health >/dev/null || exit 1`), and keeps `proxy` attached with all named volumes intact.

### Step 8 — Review Container Status
Confirm all three services (`db`, `app`, `proxy`) are `Up` and `db`/`app` report `(healthy)`:

```bash
docker compose -f docker-compose.yml ps
```

### Step 9 — Review Application and Proxy Logs
Inspect startup logs for release metadata, database migration completion, and absence of fatal errors:

```bash
docker compose -f docker-compose.yml logs --tail=100 app proxy
```

Confirm `app` logs include:
- `Release metadata: version=<VERSION> git_commit=<GIT_COMMIT> build_time=<BUILD_TIME>`
- `Server Gin berjalan di http://localhost:8080`
- Zero startup validation, database connection, or migration errors.

### Step 10 — Verify Health and Release Metadata Externally
Proceed directly to Section G to execute all post-deployment verification checks against `https://<APP_DOMAIN>/health` and `https://<APP_DOMAIN>/version`.

---

## G. Post-Deployment Verification

**Execution Context:** Production host or authorized operator workstation | POSIX shell | Replace `<APP_DOMAIN>` with the production `APP_DOMAIN` value.

### 1. Health Endpoint Verification (`GET /health`)
`main.go` registers `r.GET("/health", ...)` only (not `HEAD`). Always use a `GET`-compatible command:

```bash
curl -fsS "https://<APP_DOMAIN>/health"
```

**Expected response:** HTTP `200 OK` with JSON body:
```json
{"database":"connected","status":"ok"}
```

### 2. Release Metadata Verification (`GET /version`)

```bash
curl -fsS "https://<APP_DOMAIN>/version"
```

**Expected response:** HTTP `200 OK` with exact 3-key JSON matching the deployed build:
```json
{"version":"<RELEASE_VERSION>","gitCommit":"<GIT_COMMIT>","buildTime":"<BUILD_TIME>"}
```

### 3. Reverse Proxy, HTTPS, and Security Headers Verification

```bash
curl -fsS -D - -o /dev/null "https://<APP_DOMAIN>/version"
```

Verify:
- Valid HTTPS/TLS connection via Caddy (`proxy`) without certificate errors.
- HTTP `200` status code.
- Application security headers preserved through `proxy`: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Permissions-Policy`, `Content-Security-Policy`.

### 4. Container Health & Logs Verification

```bash
docker compose -f docker-compose.yml ps
docker compose -f docker-compose.yml logs --tail=50 app
```

Verify `db` and `app` report `healthy`, `proxy` is running, and `app` logs show the expected `Release metadata:` line without unexpected errors.

### 5. Persistent Volume Integrity Checks (Read-Only)
Confirm the production project's persistent volumes remain attached and populated:

```bash
docker volume ls --filter name=gin-books_
docker compose -f docker-compose.yml exec -T app ls -la /app/uploads/pdfs
```

Verify:
- `gin-books_pgdata`, `gin-books_pdf_uploads`, `gin-books_caddy_data`, and `gin-books_caddy_config` exist.
- `/app/uploads/pdfs` is readable inside `app` (owned by `app:app`) and retains existing PDF attachments.

### Post-Deployment Acceptance Checklist
- [ ] `docker compose -f docker-compose.yml ps` shows `db` (`healthy`), `app` (`healthy`), and `proxy` (`Up`).
- [ ] `GET /health` returns HTTP `200` with `"status":"ok"` and `"database":"connected"`.
- [ ] `GET /version` returns HTTP `200` with exact target `version`, `gitCommit`, and `buildTime`.
- [ ] HTTPS via Caddy terminates cleanly and preserves security response headers.
- [ ] `app` logs show startup release metadata and no fatal/migration/panic errors.
- [ ] Persistent volumes (`gin-books_pgdata`, `gin-books_pdf_uploads`) are intact and mounted.
- [ ] Release record (Section M) is completed and stored.

---

## H. Release Failure Criteria

### 1. Immediate Application Rollback Indicators *(When No Incompatible DB Change Occurred)*
Initiate Section I (Application Rollback) immediately if any of the following occur after `start_period` (`10s`) and healthcheck retries complete:
- **Health endpoint failure:** `GET /health` returns HTTP `503` (`"status":"unhealthy"`), non-200 status, or connection failure.
- **Incorrect release metadata:** `GET /version` returns unexpected `version`, `gitCommit`, or `buildTime` (or `"dev"` / `"unknown"` in production).
- **Application startup failure:** `app` exits non-zero, restarts in a crash loop, or fails `config.ValidateStartupConfig()`.
- **Persistent database connectivity failure:** `app` cannot connect to `db` (`database: "unreachable"` or `"error"`) while `db` itself is healthy and unchanged.
- **Reverse proxy routing failure:** `proxy` returns `502`/`503` or breaks HTTPS forwarding to `app:8080` after the `app` release.
- **Critical behavior regression:** Broken login (`/api/login`), CSRF issuance (`/api/csrf`), book listing/PDF access, or loan flows confirmed during post-deployment verification.

### 2. Investigate-First Indicators *(Hold Rollback Briefly While Diagnosing)*
Investigate logs before rolling back if:
- `app` is still within its initial 10-second `start_period` or first healthcheck interval (`15s`).
- Isolated client `4xx` errors (e.g., `401`, `403`, `429` rate limit) appear without server `5xx` errors.
- Caddy ACME certificate renewal logs transient external ACME retry warnings while existing TLS still serves HTTPS.

### 3. STOP and Escalate Indicators *(Do NOT Blindly Roll Back)*
**STOP immediately** and follow Section J & Section L if:
- `app` logs show a partial or failed database migration (`migrations.RunMigrations` / `ErrUnsafeMigrationData` / `ALTER TABLE` error).
- The failed release introduced a database schema or data transformation whose compatibility with the previous `APP_IMAGE` is unknown or incompatible.
- Any sign of persistent data corruption or missing records/PDF files is observed in `pgdata` or `pdf_uploads`.

---

## I. Application Rollback Procedure

> **Prerequisite Check:** Before running this procedure, confirm via Section L that **no incompatible database schema change** was applied by the failed release. If an incompatible database change occurred, **STOP** and escalate rather than blindly rolling back the `app` image.

**Execution Context:** Production host | Repository root (`docker-compose.yml` and `.env`) | POSIX shell (`bash`/`sh`) | Authorized operator with Docker access.

### Step 1 — Identify the Failed Release
Capture the failing release's `APP_IMAGE`, container status, and recent logs for postmortem evidence before replacing the container:

```bash
grep -E '^APP_IMAGE=' .env
docker compose -f docker-compose.yml ps
docker compose -f docker-compose.yml logs --tail=200 app proxy > /tmp/gin-books-failed-release-$(date -u +%Y%m%dT%H%M%SZ).log
```

### Step 2 — Identify the Last Known-Good Release
Retrieve the previous verified release entry from the Release Record (Section M).

### Step 3 — Retrieve Exact Previously Recorded `APP_IMAGE`
Obtain the exact previously recorded `APP_IMAGE` string (e.g., `gin-books-api:v1.0.0-<prev-git-sha>` or `<REGISTRY_REPO>/gin-books-api@sha256:<prev-digest>`).

### Step 4 — Prefer Recorded Digest and Verify Image Availability
Prefer the recorded `@sha256:` digest reference when available. Confirm the rollback image is present locally (or pullable from your external registry) **before** modifying `.env`:

```bash
# Replace <PREVIOUS_APP_IMAGE> with the recorded known-good tag or @sha256: digest
docker image inspect "<PREVIOUS_APP_IMAGE>" --format 'Id={{.Id}} Labels={{json .Config.Labels}}'
# If using an external registry and the image is not cached locally:
# docker pull "<PREVIOUS_APP_IMAGE>"
```

### Step 5 — Restore Previous `APP_IMAGE` in `.env`
Set `APP_IMAGE=<PREVIOUS_APP_IMAGE>` in `.env`. Do **not** alter `DB_PASSWORD`, `DB_NAME`, `JWT_SECRET`, `SESSION_SECRET`, or volume configuration.

### Step 6 — Validate Production Compose Configuration

```bash
docker compose -f docker-compose.yml config --quiet
docker compose -f docker-compose.yml config | grep -E '^(name:|    image:|      GIN_MODE:)'
```

Confirm `name: gin-books`, `GIN_MODE: release`, and `app` `image:` matches `<PREVIOUS_APP_IMAGE>`.

### Step 7 — Apply Previous Application Release Safely

> **WARNING:** **NEVER** run `docker compose down -v`, `docker volume rm`, or recreate `db` during an application rollback.

```bash
docker compose -f docker-compose.yml up -d --no-build --no-deps app
```

*(Using `--no-deps app` replaces only the `app` service container while leaving `db` and `proxy` running undisturbed. Wait until `docker compose -f docker-compose.yml ps` shows `app` is `healthy`. If `proxy` lost upstream state or requires restart, restart `proxy` non-destructively via `docker compose -f docker-compose.yml restart proxy`.)*

### Step 8 — Verify `/health`

```bash
curl -fsS "https://<APP_DOMAIN>/health"
```

Confirm HTTP `200 OK` and `{"database":"connected","status":"ok"}`.

### Step 9 — Verify `/version`

```bash
curl -fsS "https://<APP_DOMAIN>/version"
```

Confirm `version`, `gitCommit`, and `buildTime` match the previous known-good release.

### Step 10 — Inspect Logs

```bash
docker compose -f docker-compose.yml logs --tail=100 app proxy
```

Confirm `app` started cleanly with the restored release metadata and no database or HTTP errors occur.

### Step 11 — Record Rollback Results
Document the rollback outcome, failing release ID, restored `APP_IMAGE`, verification results, and follow-up actions in Section M.

---

## J. Database and Persistent Data Safety

### Separation of Responsibilities
| Operation | Affects `app` Image | Affects PostgreSQL Schema/Data (`pgdata`) | Affects Uploaded PDFs (`pdf_uploads`) |
|---|---|---|---|
| **Application Image Rollback** (Section I) | Yes (reverts `app` container) | **No** (preserved intact) | **No** (preserved intact) |
| **Database Schema Rollback** | No | Yes (**NOT implemented automatically**) | No |
| **Database Backup Restore** (`scripts/restore_db.py`) | No | Creates **new isolated staging DB only** | No |
| **PDF Backup Restore** (`scripts/restore_pdf.py`) | No | No | Extracts to **separate staging dir only** |

### Mandatory Safety Rules
1. **NEVER run `docker compose down -v`** during routine release, rollback, or troubleshooting. `-v` permanently deletes `pgdata`, `pdf_uploads`, `caddy_data`, and `caddy_config`.
2. **NEVER delete or prune production named volumes** (`gin-books_pgdata`, `gin-books_pdf_uploads`).
3. **NEVER assume rolling back `APP_IMAGE` reverses database migrations.** On startup, `main.go` invokes `migrations.RunMigrations(db)` (`migrations/migrate.go`), which runs GORM `AutoMigrate(&models.Book{}, &models.User{}, &models.Loan{})` plus idempotent PostgreSQL `NOT NULL`, `CHECK`, and unique-index enforcement forward-only. There is **no automated down-migration** in this repository.
4. **NEVER execute destructive SQL (`DROP TABLE`, `DROP COLUMN`, `DROP DATABASE`, `TRUNCATE`) or overwrite `gin_books_db` automatically** during an application rollback.
5. **Do NOT assume all database migrations are backward-compatible.** Formal migration backward-compatibility rules and verification are out of scope for this runbook and are scheduled for **`04A-R3-R4 — DB Migration Compatibility`**.

### STOP Condition for Incompatible Database Changes
If the failed release modified database tables, columns, constraints, or data formats in a way that is incompatible with (or of unknown compatibility with) the previous `APP_IMAGE`:
1. **STOP** the application rollback immediately.
2. **Do not** start an incompatible older `APP_IMAGE` against the mutated schema, and **do not** run destructive SQL against `gin_books_db`.
3. Capture container logs and the exact schema/migration error.
4. Escalate to the Database / Backend Engineering owner to evaluate forward-fix vs. authorized staging restore and maintenance cutover from the verified pre-release backup (`<BACKUP_ID>`).

---

## K. Backup and Recovery Reference

Full operational details are maintained in `docs/operations/backup-and-restore.md`. Only scripts actually present in `scripts/` are documented below.

> **Verification Status Notice:** All four scripts below are covered by 10 passing mocked unit tests (`scripts/test_backup_restore.py`), verifying archive security, strict manifest schema, checksum checks, lock/atomic publish behavior, and staging isolation. **Live Docker/PostgreSQL end-to-end backup and restore staging drills remain `NOT TESTED`.** On Windows hosts, invoke `python` instead of `python3`.

### 1. Create Backup (`scripts/backup.py`)
- **Purpose:** Streams a PostgreSQL custom-format dump (`pg_dump -Fc` -> `postgres.dump`) from service `db` (`${DB_NAME:-gin_books_db}`) and a compressed tar archive (`pdfs.tar.gz`) of `/app/uploads/pdfs` from service `app`, plus `SHA256SUMS` and strict 9-field `manifest.json`.
- **Preconditions:** Production stack running (`db` and `app` containers accessible via `docker compose -f docker-compose.yml`), Python 3 installed, sufficient free disk space under `./backups/`.
- **Execution Context:** Production host | Repository root | POSIX shell (`python3`) | Docker permissions.
- **Exact Command:**
  ```bash
  # Recommended during maintenance window (pauses app container for application write quiescence):
  python3 scripts/backup.py --compose-file docker-compose.yml --output-dir ./backups --pause-app

  # Online mode (emits consistency warning to stderr; does not pause app):
  python3 scripts/backup.py --compose-file docker-compose.yml --output-dir ./backups
  ```
- **Expected Artifact:** `./backups/gin-books-backup-YYYYMMDD-HHMMSS-ffffff-<8hex>/` containing exactly 4 files: `postgres.dump`, `pdfs.tar.gz`, `SHA256SUMS`, `manifest.json`.
- **Success Verification:** Command exits `0`, prints the published backup directory/ID, and passes `scripts/verify_backup.py`.
- **Safety Warning:** `--pause-app` provides **application write quiescence only** (stops `app` container); it does **not** stop direct external PostgreSQL clients (`global database write quiescence`). Online mode without `--pause-app` may produce DB/PDF mismatch if concurrent uploads/deletes occur. Never commit `./backups/` to Git; off-site copy and encryption at rest are external administrator responsibilities.

### 2. Verify Backup Integrity (`scripts/verify_backup.py`)
- **Purpose:** Strictly validates 4-file bundle completeness, 9-field manifest schema (rejecting credential/DSN patterns), SHA-256 checksums, and tar archive safety/anti-tar-bomb limits. Read-only.
- **Preconditions:** Completed backup directory `./backups/<BACKUP_ID>`.
- **Execution Context:** Host containing backup bundle | Repository root | POSIX shell (`python3`).
- **Exact Command:**
  ```bash
  python3 scripts/verify_backup.py --backup-dir "./backups/<BACKUP_ID>"
  ```
- **Expected Artifact:** None (read-only verification).
- **Success Verification:** Command exits `0` and prints `BACKUP VERIFIED: id=<BACKUP_ID> db=<DB_NAME> created_at=<UTC>`.
- **Safety Warning:** SHA-256 detects accidental corruption/truncation only, not malicious tampering if an attacker can also rewrite `SHA256SUMS` and `manifest.json`. Do not use any backup that fails verification.

### 3. Restore PostgreSQL to New Isolated Database (`scripts/restore_db.py`)
- **Purpose:** Verifies the backup bundle, creates a **brand-new** PostgreSQL database (`--target-db`), streams `postgres.dump` into `pg_restore --no-owner --no-privileges --exit-on-error`, and reports core table counts (`users`, `books`, `loans`). Never drops or overwrites an existing database.
- **Preconditions:** Verified backup bundle; `db` service running; unique `--target-db` name that does **not** already exist (never `gin_books_db`).
- **Execution Context:** Production/staging host | Repository root | POSIX shell (`python3`) | Docker permissions.
- **Exact Command:**
  ```bash
  python3 scripts/restore_db.py \
    --compose-file docker-compose.yml \
    --backup-dir "./backups/<BACKUP_ID>" \
    --target-db "gin_books_restore_<YYYYMMDD_HHMMSS>"
  ```
- **Expected Artifact:** New isolated PostgreSQL database `gin_books_restore_<YYYYMMDD_HHMMSS>` inside service `db`.
- **Success Verification:** Command exits `0` and reports verified core table presence and row counts.
- **Safety Warning:** This script restores to a **staging database only** and does **not** perform automatic production cutover. If `pg_restore` fails mid-stream after `CREATE DATABASE`, the partially populated staging database is intentionally preserved for diagnostics while production `gin_books_db` remains untouched (see `docs/operations/backup-and-restore.md` Section B.2 for authorized manual cleanup).

### 4. Restore PDFs to Separate Staging Directory (`scripts/restore_pdf.py`)
- **Purpose:** Verifies the backup bundle and safely extracts `pdfs.tar.gz` into a new or empty separate staging directory (`--staging-dir`), rejecting path traversal, symlinks, hard links, sparse/device entries, and any overlap with `/app/uploads/pdfs` or `UPLOAD_DIR`.
- **Preconditions:** Verified backup bundle; non-overlapping empty/new `--staging-dir` path (e.g., under `./restore-staging/`).
- **Execution Context:** Production/staging host | Repository root | POSIX shell (`python3`).
- **Exact Command:**
  ```bash
  python3 scripts/restore_pdf.py \
    --backup-dir "./backups/<BACKUP_ID>" \
    --staging-dir "./restore-staging/<BACKUP_ID>-pdfs"
  ```
- **Expected Artifact:** Extracted `.pdf` files under `./restore-staging/<BACKUP_ID>-pdfs`.
- **Success Verification:** Command exits `0` and prints `PDF RESTORE STAGED: ... Production PDF volume unchanged; inspect before manual cutover.` Cross-check `books.pdf_file` in the restored staging DB against extracted files (see `docs/operations/backup-and-restore.md` Section B.4).
- **Safety Warning:** Does **not** overwrite live `pdf_uploads`. Production cutover from staging DB and staging PDFs is **not automated** and requires explicit engineering/operations approval, a maintenance window, and preservation of old volume snapshots.

---

## L. Rollback Decision and Escalation

Evaluate the following decision gates in order before taking recovery action:

| Gate | Question | If YES | If NO |
|---|---|---|---|
| **1** | Did the failed release include any database schema or data migration change (`models/`, `migrations/migrate.go`)? | Proceed to **Gate 2** | **Application-only rollback is safe** -> Execute **Section I** |
| **2** | Is the database change explicitly confirmed backward-compatible with the previous `APP_IMAGE`? *(Note: formal compatibility policy pending `04A-R3-R4`)* | Proceed to **Gate 3** | **STOP & ESCALATE** (Do not start old `APP_IMAGE` against incompatible schema) |
| **3** | Is persistent data integrity (`pgdata` records and `pdf_uploads` files) certain and uncorrupted? | Proceed to **Section I** (Application-only rollback) | **STOP & ESCALATE** -> Proceed to **Gate 4** |
| **4** | Is database or PDF restoration from backup required? | Verify pre-release `<BACKUP_ID>` with `scripts/verify_backup.py`; restore **only** to isolated staging (`scripts/restore_db.py` / `scripts/restore_pdf.py`) and request explicit management/engineering approval before any production cutover | Follow engineering forward-fix plan |

### Mandatory Escalation Rules
- **Escalate immediately** to the Backend / Database Engineering owner and Operations lead whenever Gate 2 or Gate 3 fails, whenever `migrations.RunMigrations` throws an error, or whenever `db` health fails.
- **Never** perform destructive database or volume recovery (`DROP DATABASE`, volume deletion, manual table overwrite) without:
  1. Explicit written operator/owner authorization,
  2. Verified passing `scripts/verify_backup.py` evidence for the target backup bundle, and
  3. Completed isolated staging restore verification (`scripts/restore_db.py` & `scripts/restore_pdf.py`).

---

## M. Release Record and Postmortem

Complete and archive one record per production release (and update it immediately if a rollback occurs):

```markdown
## Gin Books Production Release Record

- **Release identifier:** `<e.g., v1.0.0-abc1234def56>`
- **Git SHA:** `<full 40-char commit SHA>`
- **Image reference (`APP_IMAGE`):** `<gin-books-api:v1.0.0-abc1234def56 or <repo>@sha256:...>`
- **Image digest:** `<sha256:... or N/A (local build)>`
- **Deployment date (UTC):** `<YYYY-MM-DDTHH:MM:SSZ>`
- **Operator:** `<name / handle>`
- **Previous known-good `APP_IMAGE`:** `<previous tag or @sha256:...>`
- **Pre-release backup reference (`<BACKUP_ID>`):** `<gin-books-backup-... (verified: YES/NO)>`
- **Deployment result:** `<SUCCESS / FAILED / ROLLED BACK>`
- **Health verification (`GET /health`):** `<PASS (200 {"database":"connected","status":"ok"}) / FAIL>`
- **`/version` verification (`GET /version`):** `<PASS (version=..., gitCommit=..., buildTime=...) / FAIL>`
- **Rollback status:** `<NOT REQUIRED / EXECUTED — restored <PREVIOUS_APP_IMAGE> / ESCALATED>`
- **Known incidents:** `<None / summary of errors, log path, impact window>`
- **Follow-up action:** `<None / ticket ID, owner, due date, postmortem link>`
```
