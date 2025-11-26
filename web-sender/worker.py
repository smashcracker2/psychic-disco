#!/usr/bin/env python3
"""Worker script to drive txd for pending transfers and emit receiver metadata."""
import json
import os
import re
import shutil
import subprocess
import sys
import time
from datetime import datetime
from pathlib import Path

import django

# Setup Django environment
sys.path.append(os.path.dirname(os.path.abspath(__file__)))
os.environ.setdefault('DJANGO_SETTINGS_MODULE', 'data_diode.settings')
django.setup()

from django.conf import settings  # noqa: E402
from django.utils import timezone  # noqa: E402
from sharing.models import Transfer  # noqa: E402

PROGRESS_RE = re.compile(r"(\d+(?:\.\d+)?)%")
SPEED_RE = re.compile(r"(\d+(?:\.\d+)?)\s*Mb/s")
ETA_RE = re.compile(r"ETA\s+([0-9hms]+)")
ETA_TOKEN_RE = re.compile(r"(\d+)([hms])")


def log(msg: str):
    timestamp = datetime.now().strftime('%Y-%m-%d %H:%M:%S')
    print(f"[{timestamp}] {msg}")


def parse_eta_seconds(raw: str) -> int:
    """Convert txd ETA string formats (e.g., '52s', '5m52s', '1h02m') into seconds."""
    total = 0
    for value, unit in ETA_TOKEN_RE.findall(raw):
        v = int(value)
        if unit == 'h':
            total += v * 3600
        elif unit == 'm':
            total += v * 60
        elif unit == 's':
            total += v
    return total


def build_txd_command(file_path: str) -> list[str]:
    return [
        settings.TXD_BINARY,
        '-dst', settings.TXD_DEST,
        '-file', file_path,
        '-shard', str(settings.TXD_SHARD),
        '-n', str(settings.TXD_N),
        '-k', str(settings.TXD_K),
        '-mbps', str(settings.TXD_MBPS),
    ]


def update_transfer(transfer: Transfer, **fields):
    for attr, value in fields.items():
        setattr(transfer, attr, value)
    transfer.save(update_fields=list(fields.keys()))


def mark_failed(transfer: Transfer, message: str):
    update_transfer(
        transfer,
        status='FAILED',
        error_message=message[:500],
        finished_at=timezone.now(),
    )
    log(f"Transfer #{transfer.id} failed: {message}")


def prepare_payloads(transfer: Transfer) -> tuple[Path, Path]:
    """Create outgoing copies with transfer_<id>.tmp and .json for receiver importer."""
    outgoing_dir = Path(settings.OUTGOING_DIR)
    outgoing_dir.mkdir(parents=True, exist_ok=True)

    original_path = Path(transfer.file.file.path)
    if not original_path.exists():
        raise FileNotFoundError("Source file missing on disk")

    transfer_id = str(transfer.id)
    tmp_name = f"transfer_{transfer_id}.tmp"
    json_name = f"transfer_{transfer_id}.json"

    tmp_path = outgoing_dir / tmp_name
    json_path = outgoing_dir / json_name

    shutil.copy2(original_path, tmp_path)

    metadata = {
        "recipient_username": transfer.to_username,
        "from_username": transfer.from_user.username,
        "original_name": transfer.file.original_name,
        "transfer_id": transfer_id,
        "hash": transfer.file.hash,
    }
    json_path.write_text(json.dumps(metadata), encoding="utf-8")

    return tmp_path, json_path


def send_file_via_txd(transfer: Transfer, path: Path, label: str):
    cmd = build_txd_command(str(path))
    log(f"Running txd for transfer #{transfer.id} ({label}): {' '.join(cmd)}")
    try:
        process = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            bufsize=1,
        )
    except FileNotFoundError:
        raise FileNotFoundError('txd binary not found')

    stdout_lines = []
    try:
        while True:
            line = process.stdout.readline()
            if not line:
                if process.poll() is not None:
                    break
                time.sleep(0.1)
                continue
            stdout_lines.append(line.rstrip())
            
            # Regex to capture both "600.0 MB/s" (hashing) and "200.0 Mb/s" (sending)
            # Note: txd prints "MB/s" for hashing and "Mb/s" for sending.
            speed_match = re.search(r"(\d+(?:\.\d+)?)\s*(?:MB|Mb)/s", line)
            
            update_fields = {}
            
            # Check for hashing phase
            if "hashing" in line.lower():
                if transfer.status != 'HASHING':
                    update_fields['status'] = 'HASHING'
            # Check for sending phase (progress bar or "tx done")
            elif "[" in line or "tx done" in line:
                if transfer.status != 'SENDING':
                    update_fields['status'] = 'SENDING'

            progress_match = PROGRESS_RE.search(line)
            if progress_match:
                progress = float(progress_match.group(1))
                update_fields['progress'] = min(int(progress), 100)
            
            speed_match = SPEED_RE.search(line)
            if speed_match:
                speed = float(speed_match.group(1))
                update_fields['transfer_speed_mbps'] = speed
            
            eta_match = ETA_RE.search(line)
            if eta_match:
                eta_seconds = parse_eta_seconds(eta_match.group(1))
                update_fields['eta_seconds'] = eta_seconds
            
            if update_fields:
                update_transfer(transfer, **update_fields)

        return_code = process.wait()
    finally:
        if process.stdout:
            process.stdout.close()

    if return_code != 0:
        error_excerpt = '\n'.join(stdout_lines[-5:]) if stdout_lines else f'txd exited ({label}) with errors'
        raise RuntimeError(error_excerpt)


def run_txd_for_transfer(transfer: Transfer):
    try:
        tmp_path, json_path = prepare_payloads(transfer)
    except Exception as exc:
        mark_failed(transfer, str(exc))
        return

    update_transfer(
        transfer,
        status='SENDING',
        progress=0,
        started_at=timezone.now(),
        error_message='',
    )

    try:
        send_file_via_txd(transfer, tmp_path, "data")
        send_file_via_txd(transfer, json_path, "metadata")
    except Exception as exc:
        mark_failed(transfer, str(exc))
        return
    finally:
        tmp_path.unlink(missing_ok=True)
        json_path.unlink(missing_ok=True)

    update_transfer(
        transfer,
        status='SENT',
        progress=100,
        transfer_speed_mbps=0.0,
        eta_seconds=0,
        finished_at=timezone.now(),
    )
    log(f"Transfer #{transfer.id} completed successfully")


def process_transfers():
    log('Worker started. Monitoring for pending transfers...')
    while True:
        try:
            pending_transfers = Transfer.objects.filter(status='PENDING').order_by('created_at')
            if pending_transfers.exists():
                for transfer in pending_transfers:
                    run_txd_for_transfer(transfer)
            time.sleep(2)
        except KeyboardInterrupt:
            log('Worker stopped by user.')
            break
        except Exception as exc:
            log(f'Unexpected error: {exc}')
            time.sleep(5)


if __name__ == '__main__':
    process_transfers()
