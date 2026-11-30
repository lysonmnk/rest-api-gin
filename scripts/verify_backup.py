#!/usr/bin/env python3
"""Verify integrity, package completeness, checksums, manifest schema, and archive safety."""

from __future__ import annotations

import argparse
from pathlib import Path
import sys

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from backup_common import (  # noqa: E402
    BackupError,
    add_archive_limit_args,
    limits_from_args,
    verify_backup_dir,
)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Verify Gin Books backup package integrity.")
    parser.add_argument("--backup-dir", required=True, help="Path to completed backup package directory.")
    add_archive_limit_args(parser)
    args = parser.parse_args(argv)

    try:
        limits = limits_from_args(args)
        manifest = verify_backup_dir(Path(args.backup_dir), limits=limits)
        print(
            f"BACKUP VERIFIED: id={manifest.get('backup_id')} "
            f"db={manifest.get('database_name')} created_at={manifest.get('created_at_utc')}"
        )
        return 0
    except BackupError as exc:
        print(f"BACKUP VERIFICATION FAILED: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
