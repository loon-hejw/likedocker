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
mkdir -p "$root/volumes/old"
printf 'original\n' > "$root/volumes/old/file"
ln "$root/volumes/old/file" "$root/volumes/old/other"
ln -s file "$root/volumes/old/link"
"$binary" volume migrate old
"$binary" volume migrate old
new="$root/volumes/.v2/old/data"
test "$(cat "$new/link")" = original
test "$new/file" -ef "$new/other"
test "$(stat -c %u "$new/file")" = "$uid"
printf 'named volume ownership, sharing, permissions and migration passed\n'
