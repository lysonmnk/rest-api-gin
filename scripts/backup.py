#!/usr/bin/env python3
"""Create an atomic, verified backup package for Gin Books PostgreSQL + PDF storage."""

from __future__ import annotations

import argparse
from datetime import datetime, timezone
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import tarfile
from typing import Callable

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from backup_common import (  # noqa: E402
    ArchiveLimits,
    BackupError,
    BackupRecoveryError,
    PDF_ARCHIVE_NAME,
    POSTGRES_DUMP_NAME,
    add_archive_limit_args,
    limits_from_args,
    restrict_permissions,
    run_cmd,
    validate_backup_id,
    validate_db_name,
    validate_tar_archive,
    write_checksums,
    write_manifest,
)


def _compose_prefix(compose_file: str) -> list[str]:
    return ["docker", "compose", "-f", compose_file]


def generate_backup_id(now_utc: datetime | None = None) -> str:
    """Generate a unique backup ID using UTC microsecond timestamp plus random hex suffix."""
    ts = now_utc or datetime.now(timezone.utc)
    return f"gin-books-backup-{ts.strftime('%Y%m%d-%H%M%S-%f')}-{secrets.token_hex(4)}"


def _is_service_running(
    compose_file: str,
    service: str,
    runner: Callable[..., subprocess.CompletedProcess[bytes]],
) -> bool:
    ps = run_cmd(_compose_prefix(compose_file) + ["ps", "-q", service], runner=runner)
    cid = (ps.stdout or b"").decode("utf-8", errors="replace").strip()
    if not cid:
        return False
    insp = run_cmd(["docker", "inspect", "-f", "{{.State.Running}}", cid], runner=runner)
    return (insp.stdout or b"").decode("utf-8", errors="replace").strip().lower() == "true"


def _archive_local_dir(src_dir: Path, dest_archive: Path) -> None:
    if not src_dir.is_dir():
        raise BackupError(f"PDF source directory does not exist: {src_dir}")
    with tarfile.open(dest_archive, mode="w:gz") as tf:
        for entry in sorted(src_dir.rglob("*")):
            rel = entry.relative_to(src_dir).as_posix()
            if entry.is_symlink():
                raise BackupError(f"Refusing to archive symlink from PDF storage: {entry}")
            tf.add(entry, arcname=rel, recursive=False)


def _git_commit_short(runner: Callable[..., subprocess.CompletedProcess[bytes]] | None = None) -> str:
    actual_runner = runner or subprocess.run
    try:
        res = actual_runner(
            ["git", "rev-parse", "--short", "HEAD"],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )
        if res.returncode == 0:
            val = (res.stdout or b"").decode("utf-8", errors="replace").strip()
            if val:
                return val
    except OSError:
        pass
    return "unknown"


def _acquire_backup_lock(lock_path: Path, backup_id: str) -> None:
    """Exclusively reserve a backup ID via O_CREAT | O_EXCL to prevent concurrent publication races."""
    flags = os.O_CREAT | os.O_EXCL | os.O_WRONLY
    try:
        fd = os.open(str(lock_path), flags, 0o600)
    except FileExistsError as exc:
        raise BackupError(
            f"Concurrent backup already in progress for id {backup_id!r} (lock exists: {lock_path})"
        ) from exc
    except OSError as exc:
        raise BackupError(f"Failed to acquire backup lock {lock_path}: {exc}") from exc
    try:
        os.write(fd, f"pid={os.getpid()}\n".encode("utf-8"))
    finally:
        os.close(fd)


def create_backup(
    *,
    output_dir: Path,
    compose_file: str = "docker-compose.yml",
    db_service: str = "db",
    app_service: str = "app",
    db_name: str = "gin_books_db",
    db_user: str = "postgres",
    pdf_source_dir: Path | None = None,
    backup_id: str | None = None,
    pause_app: bool = False,
    limits: ArchiveLimits | None = None,
    runner: Callable[..., subprocess.CompletedProcess[bytes]] | None = None,
) -> Path:
    """Create a complete PostgreSQL (-Fc) + PDF archive backup package safely and atomically."""
    cfg_limits = limits or ArchiveLimits()
    validated_db = validate_db_name(db_name)
    now_utc = datetime.now(timezone.utc)
    resolved_id = validate_backup_id(backup_id if backup_id is not None else generate_backup_id(now_utc))

    output_dir.mkdir(parents=True, exist_ok=True)
    restrict_permissions(output_dir, is_dir=True)
    final_dir = output_dir / resolved_id
    if final_dir.exists():
        raise BackupError(f"Backup destination already exists (refusing to overwrite): {final_dir}")

    if not pause_app:
        print(
            "[backup] WARNING: Running online backup without --pause-app. "
            "Concurrent PDF upload or delete operations may cause PostgreSQL (books.pdf_file) "
            "and PDF volume references to be inconsistent. Use --pause-app when strict "
            "cross-resource consistency is required.",
            file=sys.stderr,
        )

    lock_path = output_dir / f".lock-{resolved_id}"
    _acquire_backup_lock(lock_path, resolved_id)
    tmp_dir: Path | None = None
    was_app_running = False
    stopped_app = False
    primary_exc: BaseException | None = None
    published_dir: Path | None = None

    try:
        if final_dir.exists():
            raise BackupError(f"Backup destination already exists (refusing to overwrite): {final_dir}")

        tmp_dir = output_dir / f".tmp-{resolved_id}-{os.getpid()}-{secrets.token_hex(4)}"
        tmp_dir.mkdir(parents=True, exist_ok=False)
        restrict_permissions(tmp_dir, is_dir=True)

        if pause_app:
            was_app_running = _is_service_running(compose_file, app_service, runner)
            if was_app_running:
                print(f"[backup] Pausing {app_service} service for consistent snapshot...")
                run_cmd(_compose_prefix(compose_file) + ["stop", app_service], runner=runner)
                stopped_app = True

        # 1. Stream PostgreSQL dump (-Fc) directly to temporary file without full-RAM buffering
        dump_cmd = _compose_prefix(compose_file) + [
            "exec",
            "-T",
            db_service,
            "pg_dump",
            "-Fc",
            "-U",
            db_user,
            validated_db,
        ]
        dump_path = tmp_dir / POSTGRES_DUMP_NAME
        with dump_path.open("wb") as dump_fh:
            run_cmd(dump_cmd, runner=runner, stdout_file=dump_fh)
        restrict_permissions(dump_path, is_dir=False)
        if dump_path.stat().st_size == 0:
            raise BackupError("PostgreSQL backup produced an empty dump file")

        # 2. Query PostgreSQL version (small metadata line only)
        ver_cmd = _compose_prefix(compose_file) + [
            "exec",
            "-T",
            db_service,
            "psql",
            "-U",
            db_user,
            "-d",
            validated_db,
            "-tAc",
            "SELECT version();",
        ]
        ver_res = run_cmd(ver_cmd, runner=runner)
        pg_version = (ver_res.stdout or b"").decode("utf-8", errors="replace").strip() or "unknown"

        # 3. Stream PDF persistent volume archive directly to temp file, then validate stream on disk
        pdf_archive_path = tmp_dir / PDF_ARCHIVE_NAME
        if pdf_source_dir is not None:
            _archive_local_dir(pdf_source_dir, pdf_archive_path)
            pdf_source_desc = f"local:{pdf_source_dir}"
        else:
            tar_cmd = _compose_prefix(compose_file) + [
                "run",
                "--rm",
                "-T",
                "--no-deps",
                "--entrypoint",
                "tar",
                app_service,
                "-czf",
                "-",
                "-C",
                "/app/uploads/pdfs",
                ".",
            ]
            with pdf_archive_path.open("wb") as pdf_fh:
                run_cmd(tar_cmd, runner=runner, stdout_file=pdf_fh)
            pdf_source_desc = f"docker-volume:{app_service}:/app/uploads/pdfs"

        restrict_permissions(pdf_archive_path, is_dir=False)
        validate_tar_archive(pdf_archive_path, limits=cfg_limits)

        # 4. Compute streaming SHA-256 checksums & write strict non-secret manifest
        digests = write_checksums(tmp_dir, [POSTGRES_DUMP_NAME, PDF_ARCHIVE_NAME])
        manifest = {
            "backup_id": resolved_id,
            "created_at_utc": now_utc.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "database_name": validated_db,
            "postgres_version": pg_version,
            "pdf_source": pdf_source_desc,
            "artifacts": [POSTGRES_DUMP_NAME, PDF_ARCHIVE_NAME],
            "sha256": digests,
            "git_commit": _git_commit_short(runner),
            "consistent_pause_used": bool(stopped_app),
        }
        write_manifest(tmp_dir, manifest)

        # 5. Atomic publication while holding exclusive lock (never overwrite existing directory)
        if final_dir.exists():
            raise BackupError(f"Backup destination already exists (refusing to overwrite): {final_dir}")
        try:
            os.rename(tmp_dir, final_dir)
        except OSError as exc:
            raise BackupError(f"Failed to publish backup package to {final_dir}: {exc}") from exc
        restrict_permissions(final_dir, is_dir=True)
        published_dir = final_dir
        return final_dir
    except BaseException as exc:
        primary_exc = exc
        if tmp_dir is not None and tmp_dir.exists():
            shutil.rmtree(tmp_dir, ignore_errors=True)
        raise
    finally:
        try:
            if stopped_app and was_app_running:
                print(f"[backup] Restoring {app_service} service to original running state...")
                try:
                    run_cmd(_compose_prefix(compose_file) + ["start", app_service], runner=runner)
                except Exception as restart_exc:
                    if primary_exc is not None:
                        raise BackupRecoveryError(
                            f"Backup failed ({primary_exc}) AND failed to restart {app_service} ({restart_exc})",
                            backup_error=primary_exc,
                            recovery_error=restart_exc,
                        ) from primary_exc
                    raise BackupRecoveryError(
                        f"Backup package created at {published_dir}, but failed to restart {app_service} ({restart_exc})",
                        recovery_error=restart_exc,
                        backup_path=published_dir,
                    ) from restart_exc
        finally:
            try:
                lock_path.unlink(missing_ok=True)
            except OSError:
                pass


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Create a Gin Books PostgreSQL + PDF backup package.")
    parser.add_argument("--output-dir", default="backups", help="Directory where backup package will be created.")
    parser.add_argument("--compose-file", default="docker-compose.yml", help="Docker Compose file path.")
    parser.add_argument("--db-service", default="db", help="PostgreSQL Compose service name.")
    parser.add_argument("--app-service", default="app", help="Application Compose service name.")
    parser.add_argument("--db-name", default=os.environ.get("DB_NAME", "gin_books_db"), help="PostgreSQL database name.")
    parser.add_argument("--db-user", default=os.environ.get("DB_USER", "postgres"), help="PostgreSQL username.")
    parser.add_argument(
        "--backup-id",
        default=None,
        help=(
            "Optional explicit backup identifier (single-segment ASCII, no '..', cannot overwrite existing backup). "
            "When omitted, defaults to 'gin-books-backup-YYYYMMDD-HHMMSS-ffffff-<8hex>' (UTC)."
        ),
    )
    parser.add_argument(
        "--pause-app",
        action="store_true",
        help="Temporarily stop the app container during backup for strict DB/PDF consistency, then restore its state.",
    )
    add_archive_limit_args(parser)
    args = parser.parse_args(argv)

    try:
        limits = limits_from_args(args)
        result_dir = create_backup(
            output_dir=Path(args.output_dir),
            compose_file=args.compose_file,
            db_service=args.db_service,
            app_service=args.app_service,
            db_name=args.db_name,
            db_user=args.db_user,
            backup_id=args.backup_id,
            pause_app=args.pause_app,
            limits=limits,
        )
        print(f"BACKUP COMPLETED: {result_dir}")
        return 0
    except BackupRecoveryError as exc:
        if exc.backup_path is not None:
            print(f"BACKUP CREATED WITH APPLICATION RECOVERY FAILURE: {exc}", file=sys.stderr)
        else:
            print(f"BACKUP AND APPLICATION RECOVERY FAILED: {exc}", file=sys.stderr)
        return 1
    except BackupError as exc:
        print(f"BACKUP FAILED: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
