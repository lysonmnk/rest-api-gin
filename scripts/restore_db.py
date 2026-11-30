#!/usr/bin/env python3
"""Safely restore a verified Gin Books PostgreSQL dump into a NEW target database."""

from __future__ import annotations

import argparse
import os
from pathlib import Path
import subprocess
import sys
from typing import Callable

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from backup_common import (  # noqa: E402
    ArchiveLimits,
    BackupError,
    POSTGRES_DUMP_NAME,
    add_archive_limit_args,
    limits_from_args,
    run_cmd,
    validate_db_name,
    verify_backup_dir,
)


def restore_database(
    *,
    backup_dir: Path,
    target_db: str,
    compose_file: str = "docker-compose.yml",
    db_service: str = "db",
    db_user: str = "postgres",
    maintenance_db: str = "postgres",
    limits: ArchiveLimits | None = None,
    runner: Callable[..., subprocess.CompletedProcess[bytes]] | None = None,
) -> dict[str, str]:
    """Verify backup completeness/checksums and stream postgres.dump into a brand-new database."""
    validated_target = validate_db_name(target_db)
    validated_maint = validate_db_name(maintenance_db)
    verify_backup_dir(backup_dir, limits=limits)

    compose_prefix = ["docker", "compose", "-f", compose_file, "exec", "-T", db_service]

    # 1. Check whether target DB already exists — NEVER drop or overwrite existing DB
    exists_cmd = compose_prefix + [
        "psql",
        "-U",
        db_user,
        "-d",
        validated_maint,
        "-v",
        f"target_db={validated_target}",
        "-tAc",
        "SELECT 1 FROM pg_database WHERE datname = :'target_db';",
    ]
    exists_res = run_cmd(exists_cmd, runner=runner)
    if (exists_res.stdout or b"").decode("utf-8", errors="replace").strip() == "1":
        raise BackupError(
            f"Target database {validated_target!r} already exists; refusing to overwrite or drop existing database"
        )

    # 2. Create the brand-new target database
    create_cmd = compose_prefix + [
        "psql",
        "-U",
        db_user,
        "-d",
        validated_maint,
        "-v",
        "ON_ERROR_STOP=1",
        "-c",
        f'CREATE DATABASE "{validated_target}";',
    ]
    run_cmd(create_cmd, runner=runner)

    # 3. Stream dump file directly via stdin handle without full-file RAM buffering
    restore_cmd = compose_prefix + [
        "pg_restore",
        "--no-owner",
        "--no-privileges",
        "--exit-on-error",
        "-U",
        db_user,
        "-d",
        validated_target,
    ]
    with (backup_dir / POSTGRES_DUMP_NAME).open("rb") as dump_fh:
        run_cmd(restore_cmd, runner=runner, stdin_file=dump_fh)

    # 4. Non-destructive post-restore verification queries
    verify_cmd = compose_prefix + [
        "psql",
        "-U",
        db_user,
        "-d",
        validated_target,
        "-v",
        "ON_ERROR_STOP=1",
        "-tAc",
        "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('users','books','loans');",
    ]
    tables_res = run_cmd(verify_cmd, runner=runner)
    counts_cmd = compose_prefix + [
        "psql",
        "-U",
        db_user,
        "-d",
        validated_target,
        "-v",
        "ON_ERROR_STOP=1",
        "-tAc",
        "SELECT (SELECT COUNT(*) FROM users) || ',' || (SELECT COUNT(*) FROM books) || ',' || (SELECT COUNT(*) FROM loans);",
    ]
    counts_res = run_cmd(counts_cmd, runner=runner)

    return {
        "target_db": validated_target,
        "core_tables_found": (tables_res.stdout or b"").decode("utf-8", errors="replace").strip(),
        "record_counts_users_books_loans": (counts_res.stdout or b"").decode("utf-8", errors="replace").strip(),
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Restore a verified Gin Books PostgreSQL dump into a new isolated database."
    )
    parser.add_argument("--backup-dir", required=True, help="Path to verified backup package directory.")
    parser.add_argument("--target-db", required=True, help="Name of NEW database to create and restore into.")
    parser.add_argument("--compose-file", default="docker-compose.yml", help="Docker Compose file path.")
    parser.add_argument("--db-service", default="db", help="PostgreSQL Compose service name.")
    parser.add_argument("--db-user", default=os.environ.get("DB_USER", "postgres"), help="PostgreSQL username.")
    parser.add_argument("--maintenance-db", default="postgres", help="Maintenance DB for existence check/CREATE.")
    add_archive_limit_args(parser)
    args = parser.parse_args(argv)

    try:
        limits = limits_from_args(args)
        summary = restore_database(
            backup_dir=Path(args.backup_dir),
            target_db=args.target_db,
            compose_file=args.compose_file,
            db_service=args.db_service,
            db_user=args.db_user,
            maintenance_db=args.maintenance_db,
            limits=limits,
        )
        print(
            f"DATABASE RESTORE COMPLETED INTO NEW DB '{summary['target_db']}' "
            f"(core_tables={summary['core_tables_found']}, "
            f"counts[users,books,loans]={summary['record_counts_users_books_loans']}). "
            "Production DB unchanged; cutover not performed."
        )
        return 0
    except BackupError as exc:
        print(f"DATABASE RESTORE FAILED: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
