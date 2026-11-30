#!/usr/bin/env python3
"""Isolated automated tests for Gin Books backup, integrity verification, and restore scripts."""

from __future__ import annotations

import contextlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest import mock

SCRIPT_DIR = Path(__file__).resolve().parent
REPO_ROOT = SCRIPT_DIR.parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from backup import create_backup, generate_backup_id, main as backup_main  # noqa: E402
from backup_common import (  # noqa: E402
    ArchiveLimits,
    BackupError,
    BackupRecoveryError,
    CHECKSUMS_NAME,
    MANIFEST_NAME,
    PDF_ARCHIVE_NAME,
    POSTGRES_DUMP_NAME,
    _copy_member_stream,
    safe_extract_tar,
    sha256_file,
    validate_db_name,
    validate_manifest_schema,
    validate_tar_archive,
    verify_backup_dir,
    write_manifest,
)
from restore_db import main as restore_db_main, restore_database  # noqa: E402
from restore_pdf import main as restore_pdf_main, restore_pdfs  # noqa: E402
from verify_backup import main as verify_main  # noqa: E402


def make_tar_gz_bytes(entries: list[tuple[str, bytes]]) -> bytes:
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tf:
        for name, data in entries:
            ti = tarfile.TarInfo(name=name)
            ti.size = len(data)
            tf.addfile(ti, io.BytesIO(data))
    return buf.getvalue()


def valid_manifest_dict(backup_id: str, d_dump: str, d_pdf: str) -> dict:
    return {
        "backup_id": backup_id,
        "created_at_utc": "2026-11-30T10:00:00Z",
        "database_name": "gin_books_db",
        "postgres_version": "PostgreSQL 16.4 on x86_64",
        "pdf_source": "docker-volume:app:/app/uploads/pdfs",
        "artifacts": [POSTGRES_DUMP_NAME, PDF_ARCHIVE_NAME],
        "sha256": {POSTGRES_DUMP_NAME: d_dump, PDF_ARCHIVE_NAME: d_pdf},
        "git_commit": "abc1234",
        "consistent_pause_used": False,
    }


class BackupRestoreTests(unittest.TestCase):
    def _mock_runner_factory(
        self,
        *,
        dump_bytes: bytes = b"PGDMP_FAKE_CUSTOM_DUMP",
        tar_bytes: bytes | None = None,
        fail_dump: bool = False,
        fail_tar: bool = False,
        fail_start: bool = False,
        app_running: bool = True,
        target_exists: bool = False,
        fail_restore: bool = False,
    ):
        calls: list[list[str]] = []
        stream_records: list[tuple[str, bool, bool]] = []
        if tar_bytes is None:
            tar_bytes = make_tar_gz_bytes(
                [
                    ("book_1_100.pdf", b"%PDF-1.4\nbook1\n%%EOF\n"),
                    ("nested/book_2_200.pdf", b"%PDF-1.4\nbook2\n%%EOF\n"),
                ]
            )

        def fake_run(args, *, stdin=None, stdout=None, stderr=None, check=False):
            calls.append(list(args))
            joined = " ".join(args)

            if "pg_dump" in args:
                stream_records.append(("pg_dump", hasattr(stdin, "read"), hasattr(stdout, "write")))
                if fail_dump:
                    return subprocess.CompletedProcess(args, 1, b"", b"pg_dump simulated error")
                if hasattr(stdout, "write"):
                    stdout.write(dump_bytes)
                    return subprocess.CompletedProcess(args, 0, None, b"")
                return subprocess.CompletedProcess(args, 0, dump_bytes, b"")

            if "SELECT version();" in joined:
                return subprocess.CompletedProcess(args, 0, b"PostgreSQL 16.4 on x86_64\n", b"")

            if "--entrypoint" in args and "tar" in args:
                stream_records.append(("tar", hasattr(stdin, "read"), hasattr(stdout, "write")))
                if fail_tar:
                    return subprocess.CompletedProcess(args, 1, b"", b"tar simulated error")
                if hasattr(stdout, "write"):
                    stdout.write(tar_bytes)
                    return subprocess.CompletedProcess(args, 0, None, b"")
                return subprocess.CompletedProcess(args, 0, tar_bytes, b"")

            if "ps" in args and "-q" in args:
                return subprocess.CompletedProcess(args, 0, b"cid_app_123\n" if app_running else b"", b"")
            if args[:2] == ["docker", "inspect"]:
                return subprocess.CompletedProcess(args, 0, b"true\n" if app_running else b"false\n", b"")
            if "start" in args and fail_start:
                return subprocess.CompletedProcess(args, 1, b"", b"docker start simulated failure")
            if args[:2] == ["git", "rev-parse"]:
                return subprocess.CompletedProcess(args, 0, b"abc1234\n", b"")
            if "SELECT 1 FROM pg_database" in joined:
                return subprocess.CompletedProcess(args, 0, b"1\n" if target_exists else b"", b"")
            if "CREATE DATABASE" in joined:
                return subprocess.CompletedProcess(args, 0, b"CREATE DATABASE\n", b"")
            if "pg_restore" in args:
                has_stream_in = hasattr(stdin, "read")
                stream_records.append(("pg_restore", has_stream_in, hasattr(stdout, "write")))
                if has_stream_in:
                    _ = stdin.read()
                if fail_restore:
                    return subprocess.CompletedProcess(args, 1, b"", b"pg_restore simulated failure")
                return subprocess.CompletedProcess(args, 0, b"", b"")
            if "information_schema.tables" in joined:
                return subprocess.CompletedProcess(args, 0, b"3\n", b"")
            if "SELECT (SELECT COUNT(*) FROM users)" in joined:
                return subprocess.CompletedProcess(args, 0, b"5,12,4\n", b"")
            return subprocess.CompletedProcess(args, 0, b"", b"")

        return fake_run, calls, stream_records

    def test_online_backup_emits_consistency_warning_and_streams_to_files(self):
        with tempfile.TemporaryDirectory() as td:
            out_dir = Path(td) / "backups"
            runner, calls, streams = self._mock_runner_factory()
            stderr_buf = io.StringIO()
            with contextlib.redirect_stderr(stderr_buf):
                bdir = create_backup(
                    output_dir=out_dir,
                    backup_id="online-warn-bkp",
                    pause_app=False,
                    runner=runner,
                )
            warn_text = stderr_buf.getvalue()
            self.assertIn("WARNING", warn_text)
            self.assertIn("--pause-app", warn_text)
            self.assertFalse(any("stop app" in " ".join(c) for c in calls))
            # Confirm pg_dump and tar received file-handle stdout streams
            self.assertIn(("pg_dump", False, True), streams)
            self.assertIn(("tar", False, True), streams)
            manifest = verify_backup_dir(bdir)
            self.assertFalse(manifest["consistent_pause_used"])

    def test_pause_app_stopped_running_and_recovery_exception_matrix(self):
        with tempfile.TemporaryDirectory() as td:
            out_dir = Path(td) / "backups"

            # 1. App originally running -> stop + backup + start
            runner_ok, calls_ok, _ = self._mock_runner_factory(app_running=True)
            bdir = create_backup(
                output_dir=out_dir,
                backup_id="pause-running-ok",
                pause_app=True,
                runner=runner_ok,
            )
            joined_ok = [" ".join(c) for c in calls_ok]
            self.assertTrue(any("stop app" in c for c in joined_ok))
            self.assertTrue(any("start app" in c for c in joined_ok))
            self.assertTrue(verify_backup_dir(bdir)["consistent_pause_used"])

            # 2. App originally stopped -> NEVER start app afterward
            runner_stopped, calls_stopped, _ = self._mock_runner_factory(app_running=False)
            bdir_stopped = create_backup(
                output_dir=out_dir,
                backup_id="pause-stopped-ok",
                pause_app=True,
                runner=runner_stopped,
            )
            joined_stopped = [" ".join(c) for c in calls_stopped]
            self.assertFalse(any("stop app" in c for c in joined_stopped))
            self.assertFalse(any("start app" in c for c in joined_stopped))
            self.assertFalse(verify_backup_dir(bdir_stopped)["consistent_pause_used"])

            # 3. Backup fails + app restart succeeds -> original BackupError raised & temp cleaned
            runner_bkp_fail, calls_bf, _ = self._mock_runner_factory(fail_dump=True, app_running=True)
            with self.assertRaises(BackupError) as ctx_bf:
                create_backup(
                    output_dir=out_dir,
                    backup_id="pause-bkp-fail",
                    pause_app=True,
                    runner=runner_bkp_fail,
                )
            self.assertNotIsInstance(ctx_bf.exception, BackupRecoveryError)
            self.assertIn("pg_dump simulated error", str(ctx_bf.exception))
            self.assertTrue(any("start app" in " ".join(c) for c in calls_bf))
            self.assertFalse(any(p.name.startswith((".tmp-", ".lock-")) for p in out_dir.iterdir()))

            # 4. Backup fails AND restart fails -> preserves BOTH messages and original __cause__/traceback
            runner_both_fail, _, _ = self._mock_runner_factory(fail_dump=True, fail_start=True, app_running=True)
            with self.assertRaises(BackupRecoveryError) as ctx_both:
                create_backup(
                    output_dir=out_dir,
                    backup_id="pause-both-fail",
                    pause_app=True,
                    runner=runner_both_fail,
                )
            self.assertIn("pg_dump simulated error", str(ctx_both.exception))
            self.assertIn("docker start simulated failure", str(ctx_both.exception))
            self.assertIsNotNone(ctx_both.exception.__cause__)
            self.assertIsNotNone(ctx_both.exception.__cause__.__traceback__)
            self.assertIsNone(ctx_both.exception.backup_path)
            self.assertFalse((out_dir / "pause-both-fail").exists())
            self.assertFalse(any(p.name.startswith((".tmp-", ".lock-")) for p in out_dir.iterdir()))

            # 5. Backup succeeds BUT app restart fails -> BackupRecoveryError + CLI exits non-zero
            runner_start_fail, _, _ = self._mock_runner_factory(fail_start=True, app_running=True)
            with mock.patch("subprocess.run", side_effect=runner_start_fail):
                err_io = io.StringIO()
                out_io = io.StringIO()
                with contextlib.redirect_stderr(err_io), contextlib.redirect_stdout(out_io):
                    rc = backup_main(
                        [
                            "--output-dir",
                            str(out_dir),
                            "--backup-id",
                            "pause-restart-fail",
                            "--pause-app",
                        ]
                    )
            self.assertEqual(rc, 1)
            self.assertNotIn("BACKUP COMPLETED", out_io.getvalue())
            self.assertIn("BACKUP CREATED WITH APPLICATION RECOVERY FAILURE", err_io.getvalue())
            self.assertTrue((out_dir / "pause-restart-fail").is_dir())
            self.assertFalse(any(p.name.startswith(".lock-") for p in out_dir.iterdir()))

    def test_backup_failures_tar_corrupt_publish_and_cleanup(self):
        with tempfile.TemporaryDirectory() as td:
            out_dir = Path(td) / "backups"

            # Failed tar command
            r_tar_fail, calls_tf, _ = self._mock_runner_factory(fail_tar=True, app_running=True)
            with self.assertRaises(BackupError):
                create_backup(output_dir=out_dir, backup_id="tar-fail", pause_app=True, runner=r_tar_fail)
            self.assertFalse((out_dir / "tar-fail").exists())
            self.assertTrue(any("start app" in " ".join(c) for c in calls_tf))
            self.assertFalse(any(p.name.startswith((".tmp-", ".lock-")) for p in out_dir.iterdir()))

            # Corrupted PDF archive stream
            r_tar_bad, _, _ = self._mock_runner_factory(tar_bytes=b"NOT_A_VALID_GZIP_TAR")
            with self.assertRaises(BackupError):
                create_backup(output_dir=out_dir, backup_id="tar-corrupt", pause_app=True, runner=r_tar_bad)
            self.assertFalse((out_dir / "tar-corrupt").exists())
            self.assertFalse(any(p.name.startswith((".tmp-", ".lock-")) for p in out_dir.iterdir()))

            # Empty dump rejected
            r_empty_dump, _, _ = self._mock_runner_factory(dump_bytes=b"")
            with self.assertRaises(BackupError):
                create_backup(output_dir=out_dir, backup_id="empty-dump", pause_app=True, runner=r_empty_dump)
            self.assertFalse((out_dir / "empty-dump").exists())

            # Publication OSError converted cleanly to BackupError & cleaned up
            r_ok, _, _ = self._mock_runner_factory()
            with mock.patch("backup.os.rename", side_effect=OSError("simulated rename failure")):
                with self.assertRaises(BackupError) as ctx_pub:
                    create_backup(output_dir=out_dir, backup_id="pub-fail", pause_app=True, runner=r_ok)
            self.assertIn("Failed to publish backup package", str(ctx_pub.exception))
            self.assertFalse((out_dir / "pub-fail").exists())
            self.assertFalse(any(p.name.startswith((".tmp-", ".lock-")) for p in out_dir.iterdir()))

    def test_unique_default_backup_ids_and_concurrent_lock_collision(self):
        ids = {generate_backup_id() for _ in range(25)}
        self.assertEqual(len(ids), 25)

        with tempfile.TemporaryDirectory() as td:
            out_dir = Path(td) / "backups"
            runner, _, _ = self._mock_runner_factory()

            # Simulate an active concurrent run holding .lock-same-id during backup
            entered_second = False

            def racing_runner(args, *, stdin=None, stdout=None, stderr=None, check=False):
                nonlocal entered_second
                if "pg_dump" in args and not entered_second:
                    entered_second = True
                    with self.assertRaises(BackupError) as lock_ctx:
                        create_backup(output_dir=out_dir, backup_id="same-id", pause_app=True, runner=runner)
                    self.assertIn("Concurrent backup already in progress", str(lock_ctx.exception))
                return runner(args, stdin=stdin, stdout=stdout, stderr=stderr, check=check)

            bdir = create_backup(output_dir=out_dir, backup_id="same-id", pause_app=True, runner=racing_runner)
            self.assertTrue(bdir.is_dir())
            self.assertTrue(entered_second)
            # Duplicate explicit ID after completion also rejected
            with self.assertRaises(BackupError):
                create_backup(output_dir=out_dir, backup_id="same-id", pause_app=True, runner=runner)

    def test_integrity_strict_completeness_and_manifest_schema(self):
        with tempfile.TemporaryDirectory() as td:
            out_dir = Path(td) / "backups"
            runner, _, _ = self._mock_runner_factory()

            # 1. Extra unlisted file in backup root rejected
            b_extra = create_backup(output_dir=out_dir, backup_id="b-extra", pause_app=True, runner=runner)
            (b_extra / "stray.txt").write_text("unexpected", encoding="utf-8")
            with self.assertRaises(BackupError) as ctx:
                verify_backup_dir(b_extra)
            self.assertIn("Unexpected or unlisted file", str(ctx.exception))

            # 2. Unexpected checksum entry rejected
            b_cs_extra = create_backup(output_dir=out_dir, backup_id="b-cs-extra", pause_app=True, runner=runner)
            orig_cs = (b_cs_extra / CHECKSUMS_NAME).read_text(encoding="utf-8")
            (b_cs_extra / CHECKSUMS_NAME).write_text(orig_cs + f"{'0' * 64}  extra.bin\n", encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_cs_extra)

            # 3. Duplicate checksum entry rejected
            b_cs_dup = create_backup(output_dir=out_dir, backup_id="b-cs-dup", pause_app=True, runner=runner)
            first_line = (b_cs_dup / CHECKSUMS_NAME).read_text(encoding="utf-8").splitlines()[0]
            (b_cs_dup / CHECKSUMS_NAME).write_text(
                (b_cs_dup / CHECKSUMS_NAME).read_text(encoding="utf-8") + first_line + "\n", encoding="utf-8"
            )
            with self.assertRaises(BackupError) as ctx_dup:
                verify_backup_dir(b_cs_dup)
            self.assertIn("Duplicate checksum entry", str(ctx_dup.exception))

            # 4. Unsafe artifact name & invalid checksum lines rejected
            b_cs_unsafe = create_backup(output_dir=out_dir, backup_id="b-cs-unsafe", pause_app=True, runner=runner)
            (b_cs_unsafe / CHECKSUMS_NAME).write_text(f"{'a' * 64}  ../postgres.dump\n", encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_cs_unsafe)
            (b_cs_unsafe / CHECKSUMS_NAME).write_text("bad-line\n", encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_cs_unsafe)

            # 5. Missing artifact entry in SHA256SUMS rejected
            b_cs_miss = create_backup(output_dir=out_dir, backup_id="b-cs-miss", pause_app=True, runner=runner)
            (b_cs_miss / CHECKSUMS_NAME).write_text(first_line + "\n", encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_cs_miss)

            # 6. Duplicate/missing/tampered manifest & credential leak patterns rejected
            b_man = create_backup(output_dir=out_dir, backup_id="b-man", pause_app=True, runner=runner)
            base_man = json.loads((b_man / MANIFEST_NAME).read_text(encoding="utf-8"))

            dup_man = dict(base_man, artifacts=[POSTGRES_DUMP_NAME, POSTGRES_DUMP_NAME])
            (b_man / MANIFEST_NAME).write_text(json.dumps(dup_man), encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_man)

            extra_key_man = dict(base_man, unexpected_note="arbitrary")
            (b_man / MANIFEST_NAME).write_text(json.dumps(extra_key_man), encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_man)

            dsn_leak_man = dict(base_man, postgres_version="postgresql://admin:supersecret@db:5432/gin")
            (b_man / MANIFEST_NAME).write_text(json.dumps(dsn_leak_man), encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_man)

            (b_man / MANIFEST_NAME).write_text("{corrupt json", encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(b_man)

            # 7. CLI verify_backup.py returns 0 for clean package and 1 for tampered
            b_clean = create_backup(output_dir=out_dir, backup_id="b-clean", pause_app=True, runner=runner)
            self.assertEqual(verify_main(["--backup-dir", str(b_clean)]), 0)
            self.assertEqual(verify_main(["--backup-dir", str(b_man)]), 1)

            # 8. Direct artifact corruption & deletion (checksums/manifest untouched)
            b_corrupt_dump = create_backup(output_dir=out_dir, backup_id="b-corrupt-dump", pause_app=True, runner=runner)
            (b_corrupt_dump / POSTGRES_DUMP_NAME).write_bytes(b"TAMPERED_DUMP_BYTES")
            with self.assertRaises(BackupError) as ctx_cd:
                verify_backup_dir(b_corrupt_dump)
            self.assertIn("Checksum mismatch", str(ctx_cd.exception))

            b_deleted_pdf = create_backup(output_dir=out_dir, backup_id="b-deleted-pdf", pause_app=True, runner=runner)
            (b_deleted_pdf / PDF_ARCHIVE_NAME).unlink()
            with self.assertRaises(BackupError) as ctx_dp:
                verify_backup_dir(b_deleted_pdf)
            self.assertIn("missing", str(ctx_dp.exception).lower())

            # 9. Nonexistent directory & regular-file path rejected cleanly without side effects
            nonexistent = out_dir / "does-not-exist-bkp"
            before_entries = set(out_dir.iterdir())
            with self.assertRaises(BackupError) as ctx_ne:
                verify_backup_dir(nonexistent)
            self.assertIn("does not exist", str(ctx_ne.exception))
            self.assertFalse(nonexistent.exists())
            self.assertEqual(set(out_dir.iterdir()), before_entries)

            not_a_dir = out_dir / "regular_file.txt"
            not_a_dir.write_text("not a dir", encoding="utf-8")
            with self.assertRaises(BackupError):
                verify_backup_dir(not_a_dir)

    def test_manifest_semantic_utc_timestamps_and_null_bytes(self):
        with tempfile.TemporaryDirectory() as td:
            tdir = Path(td)
            base = valid_manifest_dict("ts-test", "a" * 64, "b" * 64)

            # Valid timestamps (standard UTC & leap-year Feb 29) and normal metadata strings
            for ts in ("2026-11-30T10:00:00Z", "2024-02-29T23:59:59Z"):
                m_ok = dict(
                    base,
                    created_at_utc=ts,
                    postgres_version="PostgreSQL 16.4 (Debian 16.4-1.pgdg120+1)",
                    pdf_source="local:/var/backups/pdfs",
                )
                validate_manifest_schema(m_ok)
                written = write_manifest(tdir, m_ok)
                self.assertTrue(written.is_file())

            # Invalid calendar / time / timezone formats rejected in both write_manifest and validate_manifest_schema
            bad_timestamps = (
                "2026-13-01T00:00:00Z",    # invalid month
                "2026-00-10T00:00:00Z",    # zero month
                "2026-04-31T00:00:00Z",    # invalid day in April
                "2026-02-29T12:00:00Z",    # non-leap-year Feb 29
                "2026-05-01T24:00:00Z",    # invalid hour
                "2026-05-01T12:60:00Z",    # invalid minute
                "2026-05-01T12:00:60Z",    # invalid second
                "2026-05-01T12:00:00",     # missing Z
                "2026-05-01T12:00:00+00:00",  # unexpected UTC offset
                "2026-05-01T12:00:00+07:00",  # unexpected offset
            )
            for bad_ts in bad_timestamps:
                bad_man = dict(base, created_at_utc=bad_ts)
                with self.assertRaises(BackupError):
                    validate_manifest_schema(bad_man)
                with self.assertRaises(BackupError):
                    write_manifest(tdir, bad_man)

            # Null bytes rejected across free-form string metadata fields consistently
            for field, val in (
                ("postgres_version", "PostgreSQL 16.4\x00injected"),
                ("pdf_source", "docker-volume:app:/app/uploads/pdfs\x00"),
                ("git_commit", "abc1234\x00"),
            ):
                nul_man = dict(base, **{field: val})
                with self.assertRaises(BackupError):
                    validate_manifest_schema(nul_man)
                with self.assertRaises(BackupError):
                    write_manifest(tdir, nul_man)

    def test_db_restore_streaming_safety_and_partial_failure(self):
        with tempfile.TemporaryDirectory() as td:
            out_dir = Path(td) / "backups"
            runner, calls, streams = self._mock_runner_factory()
            bdir = create_backup(output_dir=out_dir, backup_id="db-restore-bkp", pause_app=True, runner=runner)

            # Invalid target DB names rejected
            for bad in ("", "bad;DROP TABLE users", "1badstart", "bad-dash", "bad name", "a" * 64):
                with self.assertRaises(BackupError):
                    validate_db_name(bad)
                with self.assertRaises(BackupError):
                    restore_database(backup_dir=bdir, target_db=bad, runner=runner)

            # Existing DB refused without DROP/CREATE
            r_exists, calls_exists, _ = self._mock_runner_factory(target_exists=True)
            with self.assertRaises(BackupError):
                restore_database(backup_dir=bdir, target_db="gin_books_db", runner=r_exists)
            joined_exists = " ".join(" ".join(c) for c in calls_exists).upper()
            self.assertNotIn("DROP DATABASE", joined_exists)
            self.assertNotIn("CREATE DATABASE", joined_exists)

            # Partial pg_restore failure exits non-zero, NEVER runs DROP DATABASE
            r_fail, calls_fail, streams_fail = self._mock_runner_factory(fail_restore=True)
            with mock.patch("subprocess.run", side_effect=r_fail):
                out_io = io.StringIO()
                err_io = io.StringIO()
                with contextlib.redirect_stdout(out_io), contextlib.redirect_stderr(err_io):
                    rc = restore_db_main(
                        ["--backup-dir", str(bdir), "--target-db", "gin_books_restore_partial"]
                    )
            self.assertEqual(rc, 1)
            self.assertNotIn("COMPLETED", out_io.getvalue())
            self.assertIn("DATABASE RESTORE FAILED", err_io.getvalue())
            self.assertIn(("pg_restore", True, False), streams_fail)
            self.assertNotIn("DROP DATABASE", " ".join(" ".join(c) for c in calls_fail).upper())

            # Successful streamed restore into brand-new DB
            summary = restore_database(
                backup_dir=bdir, target_db="gin_books_restore_20261130", runner=runner
            )
            self.assertEqual(summary["target_db"], "gin_books_restore_20261130")
            self.assertEqual(summary["core_tables_found"], "3")
            self.assertEqual(summary["record_counts_users_books_loans"], "5,12,4")
            self.assertIn(("pg_restore", True, False), streams)

    def _build_package(self, base_dir: Path, name: str, tar_writer_fn) -> Path:
        bdir = base_dir / name
        bdir.mkdir(parents=True)
        (bdir / POSTGRES_DUMP_NAME).write_bytes(b"PGDMP_OK")
        arch = bdir / PDF_ARCHIVE_NAME
        with tarfile.open(arch, mode="w:gz") as tf:
            tar_writer_fn(tf)
        d1 = sha256_file(bdir / POSTGRES_DUMP_NAME)
        d2 = sha256_file(arch)
        (bdir / CHECKSUMS_NAME).write_text(
            f"{d1}  {POSTGRES_DUMP_NAME}\n{d2}  {PDF_ARCHIVE_NAME}\n", encoding="utf-8"
        )
        (bdir / MANIFEST_NAME).write_text(
            json.dumps(valid_manifest_dict(name, d1, d2)),
            encoding="utf-8",
        )
        return bdir

    def test_pdf_restore_archive_security_and_resource_limits(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            staging = root / "staging"

            def add_bytes(tf: tarfile.TarFile, arcname: str, data: bytes):
                ti = tarfile.TarInfo(name=arcname)
                ti.size = len(data)
                tf.addfile(ti, io.BytesIO(data))

            # Unsafe member paths: traversal, POSIX abs, Windows drive, backslash
            for idx, unsafe_name in enumerate(
                ("../escape.pdf", "/etc/passwd", "C:\\evil.pdf", "sub\\file.pdf", "..\\evil.pdf")
            ):
                b_bad = self._build_package(root, f"b_path_{idx}", lambda tf, n=unsafe_name: add_bytes(tf, n, b"%PDF"))
                stage_target = staging / f"bad_path_{idx}"
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_bad, staging_dir=stage_target)
                # G-2: validation happens BEFORE creating new staging directory
                self.assertFalse(stage_target.exists())

            # Unsafe member types: symlink, hardlink, FIFO, CHR, GNU sparse pax
            for idx, (mtype, link) in enumerate(
                [
                    (tarfile.SYMTYPE, "/etc/passwd"),
                    (tarfile.LNKTYPE, "/etc/shadow"),
                    (tarfile.FIFOTYPE, ""),
                    (tarfile.CHRTYPE, ""),
                    (tarfile.BLKTYPE, ""),
                ]
            ):
                def write_special(tf: tarfile.TarFile, t=mtype, ln=link):
                    ti = tarfile.TarInfo(name="special.pdf")
                    ti.type = t
                    ti.linkname = ln
                    tf.addfile(ti)

                b_spec = self._build_package(root, f"b_spec_{idx}", write_special)
                stage_target = staging / f"bad_spec_{idx}"
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_spec, staging_dir=stage_target)
                self.assertFalse(stage_target.exists())

            # Real GNU sparse PAX metadata archive entry rejected by actual validate_tar_archive() / restore_pdfs()
            def write_gnu_sparse_pax(tf: tarfile.TarFile):
                # Use PAX format entry carrying GNU.sparse.* extended headers
                pass

            b_sparse = root / "b_sparse"
            b_sparse.mkdir()
            (b_sparse / POSTGRES_DUMP_NAME).write_bytes(b"PGDMP_OK")
            sparse_arch = b_sparse / PDF_ARCHIVE_NAME
            with tarfile.open(sparse_arch, mode="w:gz", format=tarfile.PAX_FORMAT) as tf:
                ti = tarfile.TarInfo(name="sparse_book.pdf")
                ti.size = 4
                ti.pax_headers = {"GNU.sparse.size": "1048576", "GNU.sparse.numbytes": "4"}
                tf.addfile(ti, io.BytesIO(b"%PDF"))
            d1_s = sha256_file(b_sparse / POSTGRES_DUMP_NAME)
            d2_s = sha256_file(sparse_arch)
            (b_sparse / CHECKSUMS_NAME).write_text(
                f"{d1_s}  {POSTGRES_DUMP_NAME}\n{d2_s}  {PDF_ARCHIVE_NAME}\n", encoding="utf-8"
            )
            (b_sparse / MANIFEST_NAME).write_text(
                json.dumps(valid_manifest_dict("b_sparse", d1_s, d2_s)), encoding="utf-8"
            )
            with self.assertRaises(BackupError) as ctx_sparse:
                validate_tar_archive(sparse_arch)
            self.assertIn("sparse", str(ctx_sparse.exception).lower())
            sparse_stage = staging / "bad_sparse"
            with self.assertRaises(BackupError):
                restore_pdfs(backup_dir=b_sparse, staging_dir=sparse_stage)
            self.assertFalse(sparse_stage.exists())

            # Real _copy_member_stream() byte-counter mismatch & overflow tests (NO mock of _copy_member_stream)
            # 1a. Underlying stream returns fewer bytes than header member.size (20 B vs 1000 B declared)
            class _ShortStreamTar:
                def __init__(self, payload: bytes) -> None:
                    self._payload = payload

                def extractfile(self, _member: tarfile.TarInfo) -> io.BytesIO:
                    return io.BytesIO(self._payload)

            short_ti = tarfile.TarInfo(name="truncated.pdf")
            short_ti.size = 1000
            out_trunc = io.BytesIO()
            with self.assertRaises(BackupError) as ctx_trunc:
                _copy_member_stream(
                    _ShortStreamTar(b"A" * 20),  # type: ignore[arg-type]
                    short_ti,
                    out_trunc,
                    limits=ArchiveLimits(max_file_bytes=2000, max_total_bytes=4000),
                    total_actual_before=0,
                )
            self.assertIn("size mismatch", str(ctx_trunc.exception))
            self.assertEqual(len(out_trunc.getvalue()), 20)

            # 1b. Stream emitting more bytes than header member.size within limit still fails size mismatch
            out_longer = io.BytesIO()
            longer_ti = tarfile.TarInfo(name="extra_bytes.pdf")
            longer_ti.size = 50
            with self.assertRaises(BackupError) as ctx_longer:
                _copy_member_stream(
                    _ShortStreamTar(b"C" * 80),  # type: ignore[arg-type]
                    longer_ti,
                    out_longer,
                    limits=ArchiveLimits(max_file_bytes=2000, max_total_bytes=4000),
                    total_actual_before=0,
                )
            self.assertIn("size mismatch", str(ctx_longer.exception))
            self.assertEqual(len(out_longer.getvalue()), 80)

            # 1c. Real tar.gz file truncated mid-member rejected by real validate_tar_archive()
            trunc_gz_path = root / "truncated_member.tar.gz"
            tar_buf = io.BytesIO()
            with tarfile.open(fileobj=tar_buf, mode="w:") as tf_raw:
                ti = tarfile.TarInfo(name="truncated.pdf")
                ti.size = 1000
                tf_raw.addfile(ti, io.BytesIO(b"A" * 1000))
            import gzip as _gzip

            trunc_gz_path.write_bytes(_gzip.compress(tar_buf.getvalue()[: 512 + 20]))
            with self.assertRaises(BackupError):
                validate_tar_archive(trunc_gz_path)

            # 2. Stream attempting to exceed max_file_bytes & max_total_bytes rejected before writing bytes
            over_buf = io.BytesIO()
            with tarfile.open(fileobj=over_buf, mode="w:") as tf_over:
                ti2 = tarfile.TarInfo(name="over.pdf")
                ti2.size = 200
                tf_over.addfile(ti2, io.BytesIO(b"B" * 200))
            out_over = io.BytesIO()
            with tarfile.open(fileobj=io.BytesIO(over_buf.getvalue()), mode="r:") as tf_read:
                m_over = tf_read.next()
                with self.assertRaises(BackupError) as ctx_mf:
                    _copy_member_stream(
                        tf_read,
                        m_over,
                        out_over,
                        limits=ArchiveLimits(max_file_bytes=100, max_total_bytes=400),
                        total_actual_before=0,
                    )
                self.assertIn("exceeds per-file limit", str(ctx_mf.exception))
                self.assertEqual(len(out_over.getvalue()), 0)

            with tarfile.open(fileobj=io.BytesIO(over_buf.getvalue()), mode="r:") as tf_read2:
                m_over2 = tf_read2.next()
                with self.assertRaises(BackupError) as ctx_mt:
                    _copy_member_stream(
                        tf_read2,
                        m_over2,
                        out_over,
                        limits=ArchiveLimits(max_file_bytes=200, max_total_bytes=250),
                        total_actual_before=100,
                    )
                self.assertIn("exceeds total limit", str(ctx_mt.exception))
                self.assertEqual(len(out_over.getvalue()), 0)

            # Corrupted tar.gz bytes
            b_corrupt = root / "b_corrupt"
            b_corrupt.mkdir()
            (b_corrupt / POSTGRES_DUMP_NAME).write_bytes(b"PGDMP_OK")
            (b_corrupt / PDF_ARCHIVE_NAME).write_bytes(b"INVALID_GZIP_STREAM")
            d1 = sha256_file(b_corrupt / POSTGRES_DUMP_NAME)
            d2 = sha256_file(b_corrupt / PDF_ARCHIVE_NAME)
            (b_corrupt / CHECKSUMS_NAME).write_text(
                f"{d1}  {POSTGRES_DUMP_NAME}\n{d2}  {PDF_ARCHIVE_NAME}\n", encoding="utf-8"
            )
            (b_corrupt / MANIFEST_NAME).write_text(
                json.dumps(valid_manifest_dict("b_corrupt", d1, d2)), encoding="utf-8"
            )
            corrupt_stage = staging / "corrupt"
            with self.assertRaises(BackupError):
                restore_pdfs(backup_dir=b_corrupt, staging_dir=corrupt_stage)
            self.assertFalse(corrupt_stage.exists())

            # Duplicate normalized archive paths (./a.pdf and a.pdf)
            def write_dups(tf: tarfile.TarFile):
                add_bytes(tf, "./a.pdf", b"%PDF-1")
                add_bytes(tf, "a.pdf", b"%PDF-2")

            b_dup = self._build_package(root, "b_dup", write_dups)
            dup_stage = staging / "dup"
            with self.assertRaises(BackupError) as ctx_dup:
                restore_pdfs(backup_dir=b_dup, staging_dir=dup_stage)
            self.assertIn("Duplicate normalized archive path", str(ctx_dup.exception))
            self.assertFalse(dup_stage.exists())

            # Resource exhaustion limits: member count, per-file size, total size, compressed size
            b_3files = self._build_package(
                root,
                "b_3files",
                lambda tf: [add_bytes(tf, f"f{i}.pdf", b"A" * 1024) for i in range(3)],
            )
            with self.assertRaises(BackupError):
                restore_pdfs(
                    backup_dir=b_3files,
                    staging_dir=staging / "lim_members",
                    limits=ArchiveLimits(max_members=2),
                )
            self.assertFalse((staging / "lim_members").exists())

            with self.assertRaises(BackupError):
                restore_pdfs(
                    backup_dir=b_3files,
                    staging_dir=staging / "lim_file",
                    limits=ArchiveLimits(max_file_bytes=512, max_total_bytes=4096),
                )
            self.assertFalse((staging / "lim_file").exists())

            with self.assertRaises(BackupError):
                restore_pdfs(
                    backup_dir=b_3files,
                    staging_dir=staging / "lim_total",
                    limits=ArchiveLimits(max_file_bytes=2048, max_total_bytes=2500),
                )
            self.assertFalse((staging / "lim_total").exists())

            with self.assertRaises(BackupError):
                restore_pdfs(
                    backup_dir=b_3files,
                    staging_dir=staging / "lim_comp",
                    limits=ArchiveLimits(max_compressed_bytes=10),
                )
            self.assertFalse((staging / "lim_comp").exists())

            # Zero/negative limit values rejected
            with self.assertRaises(BackupError):
                ArchiveLimits(max_members=0)

            # Declared size mismatch / mid-stream write failure cleans newly created staging dir
            out_dir = root / "backups"
            runner, _, _ = self._mock_runner_factory()
            b_ok = create_backup(output_dir=out_dir, backup_id="pdf-ok-bkp", pause_app=True, runner=runner)

            # Mid-stream write failure after staging dir creation cleans up newly created staging dir
            new_fail_stage = staging / "extract_fail_new"
            orig_open = Path.open

            def fail_second_file_open(path_self: Path, mode: str = "r", *args, **kwargs):
                if path_self.name == "book_2_200.pdf" and "w" in mode:
                    raise OSError("simulated mid-extraction disk write error")
                return orig_open(path_self, mode, *args, **kwargs)

            with mock.patch.object(Path, "open", new=fail_second_file_open):
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=new_fail_stage)
            self.assertFalse(new_fail_stage.exists())

            # Extraction failure + cleanup failure in real safe_extract_tar() preserves BOTH errors & __cause__
            fail_clean_stage = staging / "extract_and_cleanup_fail"
            orig_rmtree = __import__("shutil").rmtree

            def fail_target_rmtree(path, *args, **kwargs):
                if Path(path) == fail_clean_stage:
                    raise PermissionError("simulated rmtree permission denied")
                return orig_rmtree(path, *args, **kwargs)

            with (
                mock.patch.object(Path, "open", new=fail_second_file_open),
                mock.patch("backup_common.shutil.rmtree", side_effect=fail_target_rmtree),
            ):
                with self.assertRaises(BackupError) as ctx_clean:
                    safe_extract_tar(b_ok / PDF_ARCHIVE_NAME, fail_clean_stage)
            self.assertIn("Archive extraction failed", str(ctx_clean.exception))
            self.assertIn("staging cleanup failed", str(ctx_clean.exception))
            self.assertIn("simulated rmtree permission denied", str(ctx_clean.exception))
            self.assertIsNotNone(ctx_clean.exception.__cause__)
            self.assertIn("simulated mid-extraction disk write error", str(ctx_clean.exception.__cause__))

            # Pre-existing empty staging directory is preserved on failure, partial contents removed
            existing_empty_stage = staging / "existing_empty"
            existing_empty_stage.mkdir(parents=True)
            with mock.patch("backup_common._copy_member_stream", side_effect=BackupError("simulated disk error")):
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=existing_empty_stage)
            self.assertTrue(existing_empty_stage.is_dir())
            self.assertEqual(list(existing_empty_stage.iterdir()), [])

            # Successful clean staging extraction + refusal to overwrite non-empty destination
            ok_stage = staging / "ok_pdfs"
            with mock.patch.dict(os.environ, {"UPLOAD_DIR": str(root / "active_uploads" / "pdfs")}):
                extracted = restore_pdfs(backup_dir=b_ok, staging_dir=ok_stage)
            self.assertEqual(len(extracted), 2)
            self.assertTrue((ok_stage / "book_1_100.pdf").is_file())
            self.assertTrue((ok_stage / "nested" / "book_2_200.pdf").is_file())
            with self.assertRaises(BackupError):
                restore_pdfs(backup_dir=b_ok, staging_dir=ok_stage)

            # CLI restore_pdf.py returns 0 for clean extract and 1 on limit error
            self.assertEqual(
                restore_pdf_main(["--backup-dir", str(b_ok), "--staging-dir", str(staging / "cli_ok")]),
                0,
            )
            self.assertEqual(
                restore_pdf_main(
                    [
                        "--backup-dir",
                        str(b_ok),
                        "--staging-dir",
                        str(staging / "cli_fail"),
                        "--max-members",
                        "1",
                    ]
                ),
                1,
            )

    def test_pdf_restore_destination_overlap_protection(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            out_dir = root / "backups"
            runner, _, _ = self._mock_runner_factory()
            b_ok = create_backup(output_dir=out_dir, backup_id="dest-check-bkp", pause_app=True, runner=runner)

            active_parent = root / "app_data" / "uploads"
            active_upload = active_parent / "pdfs"
            active_upload.mkdir(parents=True)
            (active_upload / "existing.pdf").write_bytes(b"%PDF")

            with mock.patch.dict(os.environ, {"UPLOAD_DIR": str(active_upload)}):
                # 1. Exact active UPLOAD_DIR
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=active_upload)
                # 2. Equivalent normalized path
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=active_parent / ".." / "uploads" / "pdfs")
                # 3. Child of UPLOAD_DIR (non-existent, clean)
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=active_upload / "restore_sub")
                # 4. Parent / ancestor of UPLOAD_DIR (cannot rely on non-empty!)
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=active_parent)
                with self.assertRaises(BackupError):
                    restore_pdfs(backup_dir=b_ok, staging_dir=root / "app_data")

                # 5. Symlinked parent pointing at active_parent (where OS supports symlinks)
                symlink_parent = root / "sym_uploads"
                try:
                    symlink_parent.symlink_to(active_parent, target_is_directory=True)
                    with self.assertRaises(BackupError):
                        restore_pdfs(backup_dir=b_ok, staging_dir=symlink_parent / "pdfs" / "child")
                    with self.assertRaises(BackupError):
                        restore_pdfs(backup_dir=b_ok, staging_dir=symlink_parent)
                except OSError:
                    # Windows without Developer Mode/admin may disallow symlink creation
                    pass

                # 6. Sibling unrelated staging directory succeeds
                clean_stage = root / "unrelated_restore_staging" / "pdfs"
                clean_stage.parent.mkdir(parents=True)
                extracted = restore_pdfs(backup_dir=b_ok, staging_dir=clean_stage)
                self.assertEqual(len(extracted), 2)

    def test_gitignore_and_dockerignore_protect_backup_artifacts(self):
        gitignore = (REPO_ROOT / ".gitignore").read_text(encoding="utf-8")
        dockerignore = (REPO_ROOT / ".dockerignore").read_text(encoding="utf-8")
        for pat in ("backups/", "restore-staging/", "*.dump", "SHA256SUMS"):
            self.assertIn(pat, gitignore)
        for pat in ("backups", "restore-staging", "*.dump"):
            self.assertIn(pat, dockerignore)


if __name__ == "__main__":
    unittest.main()
