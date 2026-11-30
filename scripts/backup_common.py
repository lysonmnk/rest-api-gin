#!/usr/bin/env python3
"""Shared helpers for Gin Books backup verification, checksums, metadata, streaming, and safe extraction."""

from __future__ import annotations

import argparse
from dataclasses import dataclass
from datetime import datetime, timezone
import hashlib
import json
import ntpath
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import tarfile
from typing import Any, BinaryIO, Callable

DB_NAME_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]{0,62}$")
BACKUP_ID_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$")
ARTIFACT_NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$")
UTC_ISO8601_RE = re.compile(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$")
SHA256_HEX_RE = re.compile(r"^[0-9a-f]{64}$")
GIT_COMMIT_RE = re.compile(r"^[A-Za-z0-9_.-]{1,64}$")

FORBIDDEN_MANIFEST_KEY_FRAGMENTS = (
    "password",
    "secret",
    "token",
    "private_key",
    "apikey",
    "api_key",
    "credential",
    "connection_string",
    "dsn",
)
FORBIDDEN_MANIFEST_VALUE_PATTERNS = (
    re.compile(r"postgres(?:ql)?://", re.IGNORECASE),
    re.compile(r"://[^/\s:@]+:[^/\s@]+@"),
    re.compile(r"\b(?:password|secret|token|api_key|apikey)\s*=", re.IGNORECASE),
    re.compile(r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----"),
)

POSTGRES_DUMP_NAME = "postgres.dump"
PDF_ARCHIVE_NAME = "pdfs.tar.gz"
CHECKSUMS_NAME = "SHA256SUMS"
MANIFEST_NAME = "manifest.json"

REQUIRED_ARTIFACTS = frozenset({POSTGRES_DUMP_NAME, PDF_ARCHIVE_NAME})
EXPECTED_PACKAGE_FILES = frozenset({POSTGRES_DUMP_NAME, PDF_ARCHIVE_NAME, CHECKSUMS_NAME, MANIFEST_NAME})
REQUIRED_MANIFEST_KEYS = frozenset(
    {
        "backup_id",
        "created_at_utc",
        "database_name",
        "postgres_version",
        "pdf_source",
        "artifacts",
        "sha256",
        "git_commit",
        "consistent_pause_used",
    }
)

# Finite archive resource limits: Gin Books caps PDF uploads at 15 MB per file;
# 32 MiB/member allows safe metadata/format headroom while bounding tar bombs.
DEFAULT_MAX_COMPRESSED_BYTES = 512 * 1024 * 1024  # 512 MiB
DEFAULT_MAX_MEMBERS = 10_000
DEFAULT_MAX_FILE_BYTES = 32 * 1024 * 1024         # 32 MiB
DEFAULT_MAX_TOTAL_BYTES = 1024 * 1024 * 1024      # 1 GiB
STREAM_CHUNK_BYTES = 1024 * 1024                  # 1 MiB


class BackupError(RuntimeError):
    """Raised when a backup, verification, or restore safety check fails."""


class BackupRecoveryError(BackupError):
    """Raised when application recovery after backup fails, preserving original failure context."""

    def __init__(
        self,
        message: str,
        *,
        backup_error: BaseException | None = None,
        recovery_error: BaseException | None = None,
        backup_path: Path | None = None,
    ) -> None:
        super().__init__(message)
        self.backup_error = backup_error
        self.recovery_error = recovery_error
        self.backup_path = backup_path


@dataclass(frozen=True)
class ArchiveLimits:
    """Finite resource-exhaustion bounds for PDF backup archive inspection and extraction."""

    max_compressed_bytes: int = DEFAULT_MAX_COMPRESSED_BYTES
    max_members: int = DEFAULT_MAX_MEMBERS
    max_file_bytes: int = DEFAULT_MAX_FILE_BYTES
    max_total_bytes: int = DEFAULT_MAX_TOTAL_BYTES

    def __post_init__(self) -> None:
        for field_name in ("max_compressed_bytes", "max_members", "max_file_bytes", "max_total_bytes"):
            val = getattr(self, field_name)
            if isinstance(val, bool) or not isinstance(val, int) or val <= 0:
                raise BackupError(f"Archive limit {field_name!r} must be a positive finite integer, got {val!r}")
        if self.max_file_bytes > self.max_total_bytes:
            raise BackupError(
                f"Archive limit max_file_bytes ({self.max_file_bytes}) cannot exceed max_total_bytes ({self.max_total_bytes})"
            )


def add_archive_limit_args(parser: argparse.ArgumentParser) -> None:
    """Register finite archive limit flags consistently across CLI entrypoints."""
    parser.add_argument(
        "--max-compressed-bytes",
        type=int,
        default=DEFAULT_MAX_COMPRESSED_BYTES,
        help=f"Maximum allowed pdfs.tar.gz compressed size in bytes (default: {DEFAULT_MAX_COMPRESSED_BYTES}).",
    )
    parser.add_argument(
        "--max-members",
        type=int,
        default=DEFAULT_MAX_MEMBERS,
        help=f"Maximum allowed tar archive entry count (default: {DEFAULT_MAX_MEMBERS}).",
    )
    parser.add_argument(
        "--max-file-bytes",
        type=int,
        default=DEFAULT_MAX_FILE_BYTES,
        help=f"Maximum allowed uncompressed size per archive file in bytes (default: {DEFAULT_MAX_FILE_BYTES}).",
    )
    parser.add_argument(
        "--max-total-bytes",
        type=int,
        default=DEFAULT_MAX_TOTAL_BYTES,
        help=f"Maximum allowed cumulative uncompressed size in bytes (default: {DEFAULT_MAX_TOTAL_BYTES}).",
    )


def limits_from_args(args: argparse.Namespace) -> ArchiveLimits:
    """Construct validated ArchiveLimits from parsed CLI arguments."""
    return ArchiveLimits(
        max_compressed_bytes=args.max_compressed_bytes,
        max_members=args.max_members,
        max_file_bytes=args.max_file_bytes,
        max_total_bytes=args.max_total_bytes,
    )


def validate_db_name(name: str) -> str:
    """Validate PostgreSQL database identifier strictly to prevent injection or unsafe names."""
    cleaned = (name or "").strip()
    if not DB_NAME_RE.match(cleaned):
        raise BackupError(
            f"Invalid database name {name!r}: must match ^[A-Za-z_][A-Za-z0-9_]{{0,62}}$"
        )
    return cleaned


def validate_backup_id(backup_id: str) -> str:
    """Validate backup identifier so directory paths stay clean and single-segment."""
    cleaned = (backup_id or "").strip()
    if not BACKUP_ID_RE.match(cleaned) or ".." in cleaned:
        raise BackupError(f"Invalid backup identifier: {backup_id!r}")
    return cleaned


def validate_artifact_filename(filename: str) -> str:
    """Validate artifact filename is a plain single-segment filename without traversal or separators."""
    if not isinstance(filename, str) or not ARTIFACT_NAME_RE.match(filename) or ".." in filename:
        raise BackupError(f"Unsafe artifact filename: {filename!r}")
    if "/" in filename or "\\" in filename or "\x00" in filename:
        raise BackupError(f"Unsafe path separator in artifact filename: {filename!r}")
    drive, _ = ntpath.splitdrive(filename)
    if drive:
        raise BackupError(f"Unsafe drive prefix in artifact filename: {filename!r}")
    return filename


def restrict_permissions(path: Path, is_dir: bool) -> None:
    """Apply restrictive POSIX permissions (0700 dirs / 0600 files) where supported."""
    try:
        os.chmod(path, 0o700 if is_dir else 0o600)
    except OSError:
        # Windows ACLs may ignore POSIX mode bits; non-fatal.
        pass


def sha256_file(path: Path) -> str:
    """Return lowercase hex SHA-256 digest for a file by streaming chunks."""
    if not path.is_file():
        raise BackupError(f"Artifact does not exist: {path}")
    h = hashlib.sha256()
    with path.open("rb") as fh:
        while True:
            chunk = fh.read(STREAM_CHUNK_BYTES)
            if not chunk:
                break
            h.update(chunk)
    return h.hexdigest()


def write_checksums(target_dir: Path, filenames: list[str]) -> dict[str, str]:
    """Compute SHA-256 digests for artifacts and write SHA256SUMS cleanly."""
    digests: dict[str, str] = {}
    lines: list[str] = []
    for fname in filenames:
        safe_name = validate_artifact_filename(fname)
        fpath = target_dir / safe_name
        if not fpath.is_file() or fpath.stat().st_size == 0:
            raise BackupError(f"Backup artifact missing or empty: {fpath}")
        digest = sha256_file(fpath)
        digests[safe_name] = digest
        lines.append(f"{digest}  {safe_name}")

    checksum_path = target_dir / CHECKSUMS_NAME
    checksum_path.write_text("\n".join(lines) + "\n", encoding="utf-8")
    restrict_permissions(checksum_path, is_dir=False)
    return digests


def parse_checksum_file(checksum_path: Path) -> dict[str, str]:
    """Parse SHA256SUMS strictly, rejecting malformed lines, duplicates, or unsafe names."""
    if checksum_path.is_symlink() or not checksum_path.is_file():
        raise BackupError(f"Checksum file not found or invalid: {checksum_path}")
    parsed: dict[str, str] = {}
    for raw_line in checksum_path.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if not line:
            continue
        match = re.match(r"^([0-9a-fA-F]{64})\s+\*?(.+)$", line)
        if not match:
            raise BackupError(f"Malformed checksum line in {checksum_path}: {raw_line!r}")
        digest, fname = match.group(1).lower(), match.group(2).strip()
        validate_artifact_filename(fname)
        if fname in parsed:
            raise BackupError(f"Duplicate checksum entry for {fname!r} in {checksum_path}")
        parsed[fname] = digest
    if not parsed:
        raise BackupError(f"Checksum file is empty: {checksum_path}")
    return parsed


def _check_manifest_value_safe(path_label: str, val: Any) -> None:
    if isinstance(val, str):
        if "\x00" in val:
            raise BackupError(f"Forbidden null byte in manifest field {path_label!r}")
        for pat in FORBIDDEN_MANIFEST_VALUE_PATTERNS:
            if pat.search(val):
                raise BackupError(f"Forbidden credential or connection string pattern in manifest field {path_label!r}")
    elif isinstance(val, dict):
        for k, v in val.items():
            key_str = str(k)
            if "\x00" in key_str:
                raise BackupError(f"Forbidden null byte in manifest key {k!r}")
            lower = key_str.lower()
            for frag in FORBIDDEN_MANIFEST_KEY_FRAGMENTS:
                if frag in lower:
                    raise BackupError(f"Forbidden sensitive key {k!r} in manifest")
            _check_manifest_value_safe(f"{path_label}.{k}", v)
    elif isinstance(val, list):
        for idx, item in enumerate(val):
            _check_manifest_value_safe(f"{path_label}[{idx}]", item)


def assert_manifest_safe(manifest: dict[str, Any]) -> None:
    """Ensure metadata manifest does not contain sensitive keys or credential-like values."""
    _check_manifest_value_safe("manifest", manifest)


def validate_manifest_schema(manifest: Any) -> dict[str, Any]:
    """Strictly validate manifest against expected schema keys, types, and secret constraints."""
    if not isinstance(manifest, dict):
        raise BackupError("Manifest must be a JSON object")

    assert_manifest_safe(manifest)

    actual_keys = set(manifest.keys())
    extra = sorted(actual_keys - REQUIRED_MANIFEST_KEYS)
    if extra:
        raise BackupError(f"Unexpected metadata field(s) in manifest: {extra}")
    missing = sorted(REQUIRED_MANIFEST_KEYS - actual_keys)
    if missing:
        raise BackupError(f"Missing required metadata field(s) in manifest: {missing}")

    validate_backup_id(str(manifest["backup_id"]) if isinstance(manifest["backup_id"], str) else "")

    created_at = manifest["created_at_utc"]
    if not isinstance(created_at, str) or not UTC_ISO8601_RE.match(created_at):
        raise BackupError(f"Invalid manifest 'created_at_utc' timestamp: {created_at!r}")
    try:
        datetime.strptime(created_at, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)
    except ValueError as exc:
        raise BackupError(f"Invalid manifest 'created_at_utc' calendar/time value: {created_at!r}") from exc

    if not isinstance(manifest["database_name"], str):
        raise BackupError("Manifest 'database_name' must be a string")
    validate_db_name(manifest["database_name"])

    pg_ver = manifest["postgres_version"]
    if not isinstance(pg_ver, str) or not pg_ver.strip():
        raise BackupError("Manifest 'postgres_version' must be a non-empty string")

    pdf_src = manifest["pdf_source"]
    if not isinstance(pdf_src, str) or not (pdf_src.startswith("docker-volume:") or pdf_src.startswith("local:")):
        raise BackupError(f"Invalid manifest 'pdf_source': {pdf_src!r}")

    artifacts = manifest["artifacts"]
    if not isinstance(artifacts, list) or not all(isinstance(a, str) for a in artifacts):
        raise BackupError("Manifest 'artifacts' must be a list of strings")
    for item in artifacts:
        validate_artifact_filename(item)
    if len(artifacts) != len(set(artifacts)):
        raise BackupError("Duplicate artifact entry in manifest 'artifacts'")
    if set(artifacts) != REQUIRED_ARTIFACTS:
        raise BackupError(
            f"Manifest 'artifacts' mismatch: expected {sorted(REQUIRED_ARTIFACTS)}, got {sorted(artifacts)}"
        )

    sha_map = manifest["sha256"]
    if not isinstance(sha_map, dict):
        raise BackupError("Manifest 'sha256' must be a dictionary")
    for k, v in sha_map.items():
        if not isinstance(k, str):
            raise BackupError("Manifest 'sha256' keys must be strings")
        validate_artifact_filename(k)
        if not isinstance(v, str) or not SHA256_HEX_RE.match(v.lower()):
            raise BackupError(f"Invalid SHA-256 hex digest in manifest for {k!r}")
    if set(sha_map.keys()) != REQUIRED_ARTIFACTS:
        raise BackupError(
            f"Manifest 'sha256' keys mismatch: expected {sorted(REQUIRED_ARTIFACTS)}, got {sorted(sha_map.keys())}"
        )

    git_commit = manifest["git_commit"]
    if not isinstance(git_commit, str) or not GIT_COMMIT_RE.match(git_commit):
        raise BackupError(f"Invalid manifest 'git_commit': {git_commit!r}")

    if not isinstance(manifest["consistent_pause_used"], bool):
        raise BackupError("Manifest 'consistent_pause_used' must be a boolean")

    return manifest


def write_manifest(target_dir: Path, manifest: dict[str, Any]) -> Path:
    """Validate against strict schema and write non-secret JSON metadata manifest."""
    validate_manifest_schema(manifest)
    manifest_path = target_dir / MANIFEST_NAME
    manifest_path.write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    restrict_permissions(manifest_path, is_dir=False)
    return manifest_path


def _normalize_member_path(raw_name: str, dest_real: Path) -> tuple[Path, str]:
    """Validate a tar member name and return resolved target path plus normalized POSIX key."""
    if not raw_name or "\x00" in raw_name:
        raise BackupError(f"Invalid archive member name: {raw_name!r}")
    if raw_name.startswith("/") or raw_name.startswith("\\"):
        raise BackupError(f"Unsafe absolute path in archive: {raw_name!r}")
    drive, _ = ntpath.splitdrive(raw_name)
    if drive:
        raise BackupError(f"Unsafe drive-qualified path in archive: {raw_name!r}")
    if "\\" in raw_name:
        raise BackupError(f"Unsafe backslash path in archive: {raw_name!r}")

    posix = PurePosixPath(raw_name)
    if posix.is_absolute() or ".." in posix.parts:
        raise BackupError(f"Unsafe path traversal in archive: {raw_name!r}")

    rel_parts = [p for p in posix.parts if p not in ("", ".")]
    target = (dest_real.joinpath(*rel_parts)).resolve() if rel_parts else dest_real
    dest_cmp = os.path.normcase(str(dest_real))
    target_cmp = os.path.normcase(str(target))
    if os.path.commonpath([dest_cmp, target_cmp]) != dest_cmp:
        raise BackupError(f"Archive member escapes destination directory: {raw_name!r}")
    norm_key = "." if not rel_parts else "/".join(rel_parts)
    return target, norm_key


def _assert_safe_member_type(member: tarfile.TarInfo) -> None:
    if member.issym():
        raise BackupError(f"Unsafe symbolic link in archive: {member.name!r}")
    if member.islnk():
        raise BackupError(f"Unsafe hard link in archive: {member.name!r}")
    if member.issparse() or any(k.startswith("GNU.sparse") for k in member.pax_headers):
        raise BackupError(f"Unsupported sparse archive entry: {member.name!r}")
    if not (member.isreg() or member.isdir()):
        raise BackupError(f"Unsupported special archive entry {member.name!r} (type={member.type!r})")
    if not isinstance(member.size, int) or member.size < 0:
        raise BackupError(f"Invalid archive member size for {member.name!r}: {member.size!r}")


def _copy_member_stream(
    tf: tarfile.TarFile,
    member: tarfile.TarInfo,
    out_fh: BinaryIO | None,
    *,
    limits: ArchiveLimits,
    total_actual_before: int,
) -> int:
    """Stream-read a regular tar member in chunks, verifying actual byte counts against size and limits."""
    src = tf.extractfile(member)
    if src is None:
        raise BackupError(f"Failed to read archive member payload: {member.name!r}")
    member_actual = 0
    with src:
        while True:
            chunk = src.read(STREAM_CHUNK_BYTES)
            if not chunk:
                break
            member_actual += len(chunk)
            if member_actual > limits.max_file_bytes:
                raise BackupError(
                    f"Archive member {member.name!r} actual payload ({member_actual} B) exceeds per-file limit ({limits.max_file_bytes} B)"
                )
            if total_actual_before + member_actual > limits.max_total_bytes:
                raise BackupError(
                    f"Archive cumulative extracted size exceeds total limit ({limits.max_total_bytes} B)"
                )
            if out_fh is not None:
                out_fh.write(chunk)
    if member_actual != member.size:
        raise BackupError(
            f"Archive member {member.name!r} size mismatch: header declared {member.size} B, payload has {member_actual} B"
        )
    return member_actual


def validate_tar_archive(
    archive_path: Path,
    dest_dir: Path | None = None,
    *,
    limits: ArchiveLimits | None = None,
) -> dict[str, int]:
    """Stream-inspect tar.gz members and reject unsafe paths, special entries, duplicates, or limit overruns."""
    cfg = limits or ArchiveLimits()
    if archive_path.is_symlink() or not archive_path.is_file():
        raise BackupError(f"PDF archive missing or invalid: {archive_path}")
    compressed_size = archive_path.stat().st_size
    if compressed_size == 0:
        raise BackupError(f"PDF archive is empty: {archive_path}")
    if compressed_size > cfg.max_compressed_bytes:
        raise BackupError(
            f"Compressed PDF archive ({compressed_size} B) exceeds limit ({cfg.max_compressed_bytes} B)"
        )

    dest_real = (dest_dir or Path("/tmp/gin-books-staging-check")).resolve()
    member_count = 0
    declared_total = 0
    actual_total = 0
    seen_paths: set[str] = set()

    try:
        with tarfile.open(archive_path, mode="r:gz") as tf:
            for member in tf:
                member_count += 1
                if member_count > cfg.max_members:
                    raise BackupError(f"Archive member count exceeds limit ({cfg.max_members})")

                _assert_safe_member_type(member)
                _, norm_key = _normalize_member_path(member.name, dest_real)
                if norm_key in seen_paths:
                    raise BackupError(f"Duplicate normalized archive path rejected: {member.name!r} ({norm_key!r})")
                seen_paths.add(norm_key)

                if member.isdir():
                    if member.size != 0:
                        raise BackupError(f"Directory entry {member.name!r} has non-zero size {member.size}")
                    continue

                if member.size > cfg.max_file_bytes:
                    raise BackupError(
                        f"Archive member {member.name!r} size ({member.size} B) exceeds limit ({cfg.max_file_bytes} B)"
                    )
                declared_total += member.size
                if declared_total > cfg.max_total_bytes:
                    raise BackupError(
                        f"Archive cumulative declared size ({declared_total} B) exceeds limit ({cfg.max_total_bytes} B)"
                    )

                actual_total += _copy_member_stream(
                    tf,
                    member,
                    None,
                    limits=cfg,
                    total_actual_before=actual_total,
                )
    except BackupError:
        raise
    except (tarfile.TarError, OSError, EOFError) as exc:
        raise BackupError(f"Corrupted or unreadable tar.gz archive {archive_path}: {exc}") from exc

    return {
        "compressed_bytes": compressed_size,
        "member_count": member_count,
        "total_bytes": actual_total,
    }


def assert_safe_staging_destination(
    staging_dir: Path,
    protected_paths: list[Path] | None = None,
) -> Path:
    """Reject staging destinations equal to, inside, or an ancestor of any protected active PDF upload path."""
    if staging_dir.is_symlink():
        raise BackupError(f"Refusing to use symlink as restore staging directory: {staging_dir}")

    resolved_staging = Path(os.path.realpath(staging_dir))
    staging_cmp = os.path.normcase(str(resolved_staging))

    candidates = list(protected_paths or [])
    if not candidates:
        candidates.append(Path("/app/uploads/pdfs"))
        env_upload = (os.environ.get("UPLOAD_DIR") or "").strip()
        if env_upload:
            candidates.append(Path(env_upload))

    for protected in candidates:
        resolved_prot = Path(os.path.realpath(protected))
        prot_cmp = os.path.normcase(str(resolved_prot))
        try:
            common = os.path.normcase(os.path.commonpath([prot_cmp, staging_cmp]))
        except ValueError:
            continue
        if common == prot_cmp:
            raise BackupError(
                f"Refusing to restore inside protected active PDF upload path: {staging_dir}"
            )
        if common == staging_cmp:
            raise BackupError(
                f"Refusing to restore to ancestor of protected active PDF upload path: {staging_dir}"
            )

    return resolved_staging


def safe_extract_tar(
    archive_path: Path,
    dest_dir: Path,
    *,
    limits: ArchiveLimits | None = None,
) -> list[Path]:
    """Validate limits/safety first, create or verify clean staging directory, and stream-extract tar.gz."""
    cfg = limits or ArchiveLimits()
    if dest_dir.is_symlink():
        raise BackupError(f"Restore destination cannot be a symlink: {dest_dir}")

    pre_existing_dir = dest_dir.exists()
    if pre_existing_dir:
        if not dest_dir.is_dir():
            raise BackupError(f"Restore destination is not a directory: {dest_dir}")
        if any(dest_dir.iterdir()):
            raise BackupError(f"Restore destination is not empty (refusing to overwrite): {dest_dir}")

    dest_real_planned = Path(os.path.realpath(dest_dir))
    validate_tar_archive(archive_path, dest_real_planned, limits=cfg)

    created_new_dir = False
    created_items: list[Path] = []
    if not pre_existing_dir:
        dest_dir.mkdir(parents=True, exist_ok=False)
        restrict_permissions(dest_dir, is_dir=True)
        created_new_dir = True

    dest_real = Path(os.path.realpath(dest_dir))
    extracted_files: list[Path] = []
    seen_paths: set[str] = set()
    member_count = 0
    actual_total = 0

    try:
        with tarfile.open(archive_path, mode="r:gz") as tf:
            for member in tf:
                member_count += 1
                if member_count > cfg.max_members:
                    raise BackupError(f"Archive member count exceeds limit ({cfg.max_members})")

                _assert_safe_member_type(member)
                target, norm_key = _normalize_member_path(member.name, dest_real)
                if norm_key in seen_paths:
                    raise BackupError(f"Duplicate normalized archive path rejected: {member.name!r}")
                seen_paths.add(norm_key)

                if member.isdir():
                    if norm_key != "." and not target.exists():
                        target.mkdir(parents=True, exist_ok=True)
                        restrict_permissions(target, is_dir=True)
                        created_items.append(target)
                    continue

                if member.size > cfg.max_file_bytes:
                    raise BackupError(
                        f"Archive member {member.name!r} size ({member.size} B) exceeds limit ({cfg.max_file_bytes} B)"
                    )

                if not target.parent.exists():
                    target.parent.mkdir(parents=True, exist_ok=True)
                    created_items.append(target.parent)

                with target.open("wb") as out_fh:
                    written = _copy_member_stream(
                        tf,
                        member,
                        out_fh,
                        limits=cfg,
                        total_actual_before=actual_total,
                    )
                actual_total += written
                restrict_permissions(target, is_dir=False)
                created_items.append(target)
                extracted_files.append(target)
    except Exception as extract_exc:
        cleanup_exc: Exception | None = None
        try:
            if created_new_dir and dest_dir.exists():
                shutil.rmtree(dest_dir)
            elif not created_new_dir and dest_dir.is_dir():
                for child in list(dest_dir.iterdir()):
                    if child.is_dir() and not child.is_symlink():
                        shutil.rmtree(child)
                    else:
                        child.unlink()
        except Exception as exc:
            cleanup_exc = exc
        if cleanup_exc is not None:
            raise BackupError(
                f"Archive extraction failed ({extract_exc}) AND staging cleanup failed ({cleanup_exc})"
            ) from extract_exc
        if isinstance(extract_exc, BackupError):
            raise
        raise BackupError(f"Failed to extract archive {archive_path}: {extract_exc}") from extract_exc

    return extracted_files


def verify_backup_dir(
    backup_dir: Path,
    *,
    limits: ArchiveLimits | None = None,
) -> dict[str, Any]:
    """Verify strict package completeness, checksums, manifest schema, and PDF archive safety."""
    if backup_dir.is_symlink() or not backup_dir.is_dir():
        raise BackupError(f"Backup directory does not exist or is invalid: {backup_dir}")

    # Enforce strict completeness of backup root: no extra files, symlinks, or subdirectories allowed.
    present_names: set[str] = set()
    for entry in backup_dir.iterdir():
        if entry.is_symlink():
            raise BackupError(f"Unexpected symbolic link in backup package: {entry.name!r}")
        if not entry.is_file():
            raise BackupError(f"Unexpected non-file entry in backup package: {entry.name!r}")
        if entry.name not in EXPECTED_PACKAGE_FILES:
            raise BackupError(f"Unexpected or unlisted file in backup package: {entry.name!r}")
        present_names.add(entry.name)

    missing_files = sorted(EXPECTED_PACKAGE_FILES - present_names)
    if missing_files:
        raise BackupError(f"Backup package incomplete; missing file(s): {missing_files}")

    manifest_path = backup_dir / MANIFEST_NAME
    try:
        manifest_raw = json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise BackupError(f"Invalid manifest JSON {manifest_path}: {exc}") from exc
    manifest = validate_manifest_schema(manifest_raw)

    checksums = parse_checksum_file(backup_dir / CHECKSUMS_NAME)
    unexpected_cs = sorted(set(checksums.keys()) - REQUIRED_ARTIFACTS)
    if unexpected_cs:
        raise BackupError(f"{CHECKSUMS_NAME} contains unexpected artifact entry: {unexpected_cs}")
    missing_cs = sorted(REQUIRED_ARTIFACTS - set(checksums.keys()))
    if missing_cs:
        raise BackupError(f"{CHECKSUMS_NAME} missing entry for: {missing_cs}")

    manifest_sha = manifest["sha256"]
    for required in sorted(REQUIRED_ARTIFACTS):
        fpath = backup_dir / required
        if not fpath.is_file() or fpath.stat().st_size == 0:
            raise BackupError(f"Required backup artifact missing or empty: {fpath}")
        actual = sha256_file(fpath)
        if actual != checksums[required]:
            raise BackupError(
                f"Checksum mismatch for {required} vs {CHECKSUMS_NAME}: expected {checksums[required]}, got {actual}"
            )
        if actual != manifest_sha[required].lower():
            raise BackupError(
                f"Checksum mismatch for {required} vs {MANIFEST_NAME}: expected {manifest_sha[required]}, got {actual}"
            )

    validate_tar_archive(backup_dir / PDF_ARCHIVE_NAME, limits=limits)
    return manifest


def run_cmd(
    args: list[str],
    *,
    runner: Callable[..., subprocess.CompletedProcess[bytes]] | None = None,
    stdin_file: BinaryIO | None = None,
    stdout_file: BinaryIO | None = None,
) -> subprocess.CompletedProcess[bytes]:
    """Run an external command safely with optional streaming file handles and no secret echoing."""
    actual_runner = runner or subprocess.run
    try:
        proc = actual_runner(
            args,
            stdin=stdin_file,
            stdout=stdout_file if stdout_file is not None else subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )
    except OSError as exc:
        raise BackupError(f"Failed to execute command {args[0]!r}: {exc}") from exc
    if proc.returncode != 0:
        err_text = (proc.stderr or b"").decode("utf-8", errors="replace").strip()
        raise BackupError(
            f"Command failed (exit={proc.returncode}): {' '.join(args[:4])} ... stderr={err_text}"
        )
    return proc
