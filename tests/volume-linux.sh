#!/usr/bin/env bash
# Run as root on a disposable Linux test host with a static busybox.
set -euo pipefail
if [[ ${1:-} != --private ]]; then
    exec unshare --mount --propagation private -- "$0" --private "$@"
fi
binary=$(realpath "$2")
root=/var/lib/likedocker
mount -t tmpfs -o mode=0700,size=256m tmpfs "$root"
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
printf 'root:200000:655360\n' > "$fixture/subids"
mount --bind "$fixture/subids" /etc/subuid
mount --bind "$fixture/subids" /etc/subgid
mkdir -p "$fixture/image"/{bin,proc,sys,dev,etc,data,tmp}
cp /usr/bin/busybox "$fixture/image/bin/busybox"
tar -C "$fixture/image" -cf "$fixture/image.tar" bin proc sys dev etc data tmp
"$binary" image import "$fixture/image.tar" volume-test:local
run() { "$binary" run --network none --image volume-test:local -v shared:/data -- /bin/busybox sh -ec "$1"; }
run 'echo first > /data/first; /bin/busybox stat -c %u /data/first | /bin/busybox grep -qx 0'
run 'read value < /data/first; test "$value" = first; echo second > /data/second'
back="$root/volumes/.v2/shared/data"
uid=$(stat -c %u "$back/first")
test "$uid" -ge 65536
test "$(stat -c %u "$back/second")" = "$uid"
for path in "$root" "$root/containers" "$root/volumes" "$root/volumes/.v2/shared"; do test "$(stat -c %a "$path")" = 700; done
if setpriv --reuid 65534 --regid 65534 --clear-groups test -r "$back/first"; then exit 1; fi
if "$binary" run --privileged --network none --image volume-test:local -v shared:/data -- /bin/busybox true; then exit 1; fi
# Exercise the public foreground exec contract in a running restricted service.
container=$("$binary" run -d --network none --image volume-test:local -v shared:/data -- /bin/busybox sleep 120)
stop_service() { "$binary" stop "$container" >/dev/null || true; }
trap 'stop_service; rm -rf -- "$fixture"' EXIT
if "$binary" volume rm shared; then exit 1; fi
python3 - "$binary" "$container" "$back" <<'PY'
import os, signal, subprocess, sys, time
from pathlib import Path
binary, container, backing = sys.argv[1:]
command = [binary, "exec", container, "--", "/bin/busybox"]
def wait_for(predicate):
    deadline = time.monotonic() + 10
    while not predicate():
        if time.monotonic() > deadline:
            raise AssertionError("foreground command did not reach expected state")
        time.sleep(.05)

for sig, script in [
    (signal.SIGINT, "trap 'exit 23' INT; echo $$ > /data/int; while :; do /bin/busybox sleep .1; done"),
    (signal.SIGKILL, "echo $$ > /data/kill; exec /bin/busybox sleep 60"),
]:
    marker = Path(backing, "int" if sig == signal.SIGINT else "kill")
    with subprocess.Popen(command + ["sh", "-c", script], stdout=subprocess.DEVNULL) as p:
        wait_for(lambda: marker.exists() and marker.stat().st_size > 0)
        pid = int(marker.read_text())
        os.kill(p.pid, sig)
        assert p.wait(timeout=10) == (23 if sig == signal.SIGINT else -signal.SIGKILL)
        wait_for(lambda: subprocess.run(command + ["test", "!", "-e", f"/proc/{pid}"]).returncode == 0)
    subprocess.run(command + ["true"], check=True)
PY
stop_service
trap 'rm -rf -- "$fixture"' EXIT
mkdir -p "$root/volumes/old/tmp"
chmod 1777 "$root/volumes/old/tmp"
touch "$root/volumes/old/tmp/legacy"
chown 65534 "$root/volumes/old/tmp/legacy"
printf 'original\n' > "$root/volumes/old/file"
ln "$root/volumes/old/file" "$root/volumes/old/other"
ln -s file "$root/volumes/old/link"
if "$binary" volume migrate old; then exit 1; fi
(cd / && LIKEDOCKER_ROOT=var/lib/likedocker "$binary" volume migrate old --legacy-nobody)
"$binary" volume migrate old --legacy-nobody
new="$root/volumes/.v2/old/data"
test "$(stat -c %a "$new/tmp")" = 1777
test "$(stat -c %u "$new/tmp/legacy")" = "$uid"
test "$(cat "$new/link")" = original
test "$new/file" -ef "$new/other"
test "$(stat -c %u "$new/file")" = "$uid"
printf 'named volume ownership, sharing, permissions and migration passed\n'
