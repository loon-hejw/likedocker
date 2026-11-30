#!/usr/bin/env python3
"""Download and verify build inputs. The release never invokes this script."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import hashlib
import subprocess

BASE = Path(__file__).resolve().parents[1]
CACHE = BASE / "bin/macos-build/downloads"


def fetch(record):
    name, version, checksum, url = record.split()
    target = CACHE / url.rsplit("/", 1)[1]
    if target.is_file() and hashlib.sha256(target.read_bytes()).hexdigest() == checksum:
        return
    temp = target.with_suffix(target.suffix + ".part")
    subprocess.run(["/usr/bin/curl", "-fLsS", "--proto", "=https", "--proto-redir", "=https",
                    "--retry", "3", "--connect-timeout", "15", "--max-time", "600",
                    url, "-o", str(temp)], check=True)
    if hashlib.sha256(temp.read_bytes()).hexdigest() != checksum:
        raise ValueError(f"SHA-256 mismatch for {name} {version}")
    temp.replace(target)
    print(f"verified {name} {version}", flush=True)


if __name__ == "__main__":
    CACHE.mkdir(parents=True, exist_ok=True)
    with ThreadPoolExecutor(max_workers=5) as pool:
        list(pool.map(fetch, (BASE / "scripts/macos-sources.lock").read_text().splitlines()))
