#!/usr/bin/env python3
"""Worker script to drive txd for pending transfers."""
import os
import sys
import time
import subprocess
import re
from datetime import datetime

import django

# Setup Django environment
sys.path.append(os.path.dirname(os.path.abspath(__file__)))
os.environ.setdefault('DJANGO_SETTINGS_MODULE', 'data_diode.settings')
django.setup()

from django.conf import settings
from django.utils import timezone
from sharing.models import Transfer

PROGRESS_RE = re.compile(r"(\d+(?:\.\d+)?)%")


def log(msg: str):
    timestamp = datetime.now().strftime('%Y-%m-%d %H:%M:%S')
    print(f"[{timestamp}] {msg}")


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


def run_txd_for_transfer(transfer: Transfer):
    file_field = transfer.file.file
    file_path = file_field.path
    if not os.path.exists(file_path):
        mark_failed(transfer, 'Source file missing on disk')
        return

    cmd = build_txd_command(file_path)
    log(f"Running txd for transfer #{transfer.id}: {' '.join(cmd)}")
    update_transfer(
        transfer,
        status='SENDING',
        progress=0,
        started_at=timezone.now(),
        error_message='',
    )

    try:
        process = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            bufsize=1,
        )
    except FileNotFoundError:
        mark_failed(transfer, 'txd binary not found')
        return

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
            match = PROGRESS_RE.search(line)
            if match:
                progress = float(match.group(1))
                update_transfer(transfer, progress=min(int(progress), 100))

        return_code = process.wait()
    finally:
        if process.stdout:
            process.stdout.close()

    if return_code == 0:
        update_transfer(
            transfer,
            status='SENT',
            progress=100,
            finished_at=timezone.now(),
        )
        log(f"Transfer #{transfer.id} completed successfully")
    else:
        error_excerpt = '\n'.join(stdout_lines[-5:]) if stdout_lines else 'txd exited with errors'
        mark_failed(transfer, error_excerpt)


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
