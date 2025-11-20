#!/usr/bin/env python3
"""Importer script to move completed incoming transfers into per-user received folders."""
import json
import os
import shutil
import sys
import time
from pathlib import Path

import django


BASE_DIR = Path(__file__).resolve().parent
sys.path.append(str(BASE_DIR))
os.environ.setdefault("DJANGO_SETTINGS_MODULE", "data_diode.settings")
django.setup()

from django.conf import settings  # noqa: E402
from django.contrib.auth import get_user_model  # noqa: E402
from files.models import ReceivedFile  # noqa: E402


INCOMING_DIR = Path(settings.INCOMING_DIR)
UNASSIGNED_DIR = Path(settings.UNASSIGNED_DIR)
RECEIVED_ROOT = Path(settings.RECEIVED_ROOT)
FILE_PATTERN = "transfer_*.tmp"


def log(message: str):
    timestamp = time.strftime("%Y-%m-%d %H:%M:%S")
    print(f"[{timestamp}] {message}")


def ensure_directories():
    INCOMING_DIR.mkdir(parents=True, exist_ok=True)
    UNASSIGNED_DIR.mkdir(parents=True, exist_ok=True)
    RECEIVED_ROOT.mkdir(parents=True, exist_ok=True)


def safe_move(src: Path, dest: Path) -> Path:
    dest.parent.mkdir(parents=True, exist_ok=True)
    candidate = dest
    counter = 1
    while candidate.exists():
        candidate = dest.with_name(f"{dest.stem}_{counter}{dest.suffix}")
        counter += 1
    shutil.move(src, candidate)
    return candidate


def move_to_unassigned(tmp_path: Path, meta_path: Path | None, reason: str):
    target_dir = UNASSIGNED_DIR / tmp_path.stem
    target_dir.mkdir(parents=True, exist_ok=True)
    shutil.move(tmp_path, target_dir / tmp_path.name)
    if meta_path and meta_path.exists():
        shutil.move(meta_path, target_dir / meta_path.name)
    log(f"Moved {tmp_path.name} to unassigned: {reason}")


def load_metadata(meta_path: Path) -> dict:
    with meta_path.open("r", encoding="utf-8") as handle:
        return json.load(handle)


def process_ready_transfer(tmp_path: Path) -> bool:
    meta_path = tmp_path.with_suffix(".json")
    if not meta_path.exists():
        return False

    try:
        meta = load_metadata(meta_path)
    except Exception as exc:
        move_to_unassigned(tmp_path, meta_path, f"invalid metadata ({exc})")
        return True

    recipient_username = meta.get("recipient_username")
    if not recipient_username:
        move_to_unassigned(tmp_path, meta_path, "missing recipient_username")
        return True

    recipient = get_user_model().objects.filter(username=recipient_username).first()
    if not recipient:
        move_to_unassigned(tmp_path, meta_path, f"unknown recipient {recipient_username}")
        return True

    from_username = meta.get("from_username") or "unknown"
    original_name = meta.get("original_name") or tmp_path.name
    transfer_id = str(meta.get("transfer_id") or tmp_path.stem.replace("transfer_", ""))

    dest_dir = RECEIVED_ROOT / recipient.username / "received" / f"from_{from_username}"
    dest_path = safe_move(tmp_path, dest_dir / original_name)

    ReceivedFile.objects.create(
        owner=recipient,
        from_username=from_username,
        original_name=dest_path.name,
        storage_path=str(dest_path),
        size=dest_path.stat().st_size if dest_path.exists() else None,
        hash=meta.get("hash") or None,
        transfer_id=transfer_id,
    )

    meta_path.unlink(missing_ok=True)
    log(f"Imported transfer {transfer_id} for {recipient.username} -> {dest_path}")
    return True


def run_importer():
    log(f"Importer watching {INCOMING_DIR}...")
    ensure_directories()
    while True:
        try:
            processed = False
            for tmp_path in INCOMING_DIR.glob(FILE_PATTERN):
                processed |= process_ready_transfer(tmp_path)

            if not processed:
                time.sleep(2)
        except KeyboardInterrupt:
            log("Importer stopped by user.")
            break
        except Exception as exc:  # pragma: no cover - best-effort logging
            log(f"Unexpected error: {exc}")
            time.sleep(5)


if __name__ == "__main__":
    run_importer()
