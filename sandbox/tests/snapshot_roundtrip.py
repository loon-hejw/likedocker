"""Measure public resume through an IPC round trip to the original Python process."""
import base64
import json
import math
import statistics
import time

from cluster_capacity import until

RESIDENT = """
import hashlib, os, secrets, socket, tempfile, uuid
secret = secrets.token_bytes(32)
handle = tempfile.TemporaryFile()
handle.write(secrets.token_bytes(32))
handle.flush()
def token():
    handle.seek(0)
    return hashlib.sha256(secret + handle.read()).hexdigest()
sock = socket.socket(socket.AF_UNIX)
sock.bind("memory-probe.sock")
sock.listen()
print(token(), flush=True)
while True:
    conn, _ = sock.accept()
    with conn:
        conn.sendall((token() + ' ' + open('/proc/sys/kernel/random/uuid').read().strip()).encode())
"""
READ = """
import socket
with socket.socket(socket.AF_UNIX) as s:
    s.connect('memory-probe.sock')
    print(s.recv(128).decode())
"""


def exercise_snapshot(apis, tracked, profile, rounds, memory_mib, backend):
    alice, *others = apis
    task = alice.request("POST", "/v1/sandboxes", {"driver": "microvm", "kind": "session", "storage": profile,
                         "cpus": 1, "memory_mib": memory_mib, "disk_gib": 2}, "memory-roundtrip", 202)
    sid = task["id"]
    tracked.append((alice, sid))
    alice.task(sid, "running")
    root = "/v1/sandboxes/" + sid
    for outsider in others:
        for op in ("pause", "resume"):
            outsider.request("POST", root + "/" + op, expected=404)
    job = alice.request("POST", root + "/processes", {"args": ["python3", "-u", "-c", RESIDENT], "timeout_seconds": 600}, expected=201)
    pid = job["process_id"]

    def ready():
        page = alice.request("GET", root + "/processes/" + pid + "/output")
        data = b"".join(base64.b64decode(frame["data"]) for frame in page["frames"])
        if page["state"] == "exited":
            raise RuntimeError(data.decode(errors="replace"))
        return data.decode().strip() or None

    original = until(ready, 30)
    samples, uuids = [], set()
    for i in range(rounds):
        assert alice.request("POST", root + "/pause")["state"] == "paused"
        begin = time.monotonic_ns()
        restored = alice.request("POST", root + "/resume")
        assert restored["state"] == "running" and restored["resume_mode"] == "memory", restored
        ready_ms = (time.monotonic_ns() - begin) / 1e6
        read = alice.request("POST", root + "/call", {"op": "exec", "args": ["python3", "-c", READ]})
        elapsed = (time.monotonic_ns() - begin) / 1e6
        assert read.get("exit_code", 0) == 0, read
        token, uuid = read["stdout"].split()
        assert token == original and uuid not in uuids
        uuids.add(uuid)
        samples.append(round(elapsed, 2))
        print(json.dumps({"round": i + 1, "resume_ready_ms": round(ready_ms, 2), "resume_to_python_ms": samples[-1]}), flush=True)
    p50 = statistics.median(samples)
    print(json.dumps({"rounds": rounds, "failures": 0, "backend": backend, "memory_mib": memory_mib,
                      "p50_ms": p50, "p95_ms": sorted(samples)[math.ceil(.95 * rounds) - 1]}), flush=True)
    if rounds >= 50 and p50 >= 150:
        raise AssertionError(f"resume P50 {p50} ms exceeds the 150 ms release gate")
