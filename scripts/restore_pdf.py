#!/usr/bin/env python3
"""Safely restore a verified Gin Books PDF archive into a separate staging directory."""

from __future__ import annotations

import argparse
from pathlib import Path
import sys

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from backup_common import (  # noqa: E402
    ArchiveLimits,
    BackupError,
    PDF_ARCHIVE_NAME,
    add_archive_limit_args,
    assert_safe_staging_destination,
    limits_from_args,
    safe_extract_tar,
    verify_backup_dir,
)


def restore_pdfs(
    *,
    backup_dir: Path,
    staging_dir: Path,
    limits: ArchiveLimits | None = None,
    protected_paths: list[Path] | None = None,
) -> list[Path]:
    """Verify destination safety, checksum, and archive bounds, then extract PDFs into staging."""
    assert_safe_staging_destination(staging_dir, protected_paths=protected_paths)
    verify_backup_dir(backup_dir, limits=limits)
    extracted = safe_extract_tar(backup_dir / PDF_ARCHIVE_NAME, staging_dir, limits=limits)
    return extracted


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Safely extract Gin Books PDF backup archive into a separate staging directory."
    )
    parser.add_argument("--backup-dir", required=True, help="Path to verified backup package directory.")
    parser.add_argument(
        "--staging-dir",
        required=True,
        help="New or empty staging directory for restored PDFs (must not overlap active PDF volume).",
    )
    add_archive_limit_args(parser)
    args = parser.parse_args(argv)

    try:
        limits = limits_from_args(args)
        files = restore_pdfs(
            backup_dir=Path(args.backup_dir),
            staging_dir=Path(args.staging_dir),
            limits=limits,
        )
        pdf_count = sum(1 for f in files if f.suffix.lower() == ".pdf")
        print(
            f"PDF RESTORE STAGED: {len(files)} files extracted ({pdf_count} .pdf files) into '{args.staging_dir}'. "
            "Production PDF volume unchanged; inspect before manual cutover."
        )
        return 0
    except BackupError as exc:
        print(f"PDF RESTORE FAILED: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
