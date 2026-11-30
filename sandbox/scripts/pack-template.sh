#!/usr/bin/env bash
# Finish a freshly bootstrapped trusted Debian root directory.
set -euo pipefail
if (( $# != 3 )); then echo "usage: $0 BOOTSTRAPPED_ROOT GUEST_BINARY NEW_TEMPLATE.ext4" >&2; exit 2; fi
root=$(realpath "$1"); guest=$(realpath "$2"); out=$(realpath -m "$3")
[[ "$root" != / && -f "$root/etc/debian_version" && ! -e "$out" ]]
chroot "$root" groupadd --gid 1000 sandbox
chroot "$root" useradd --uid 1000 --gid 1000 --create-home --shell /bin/bash sandbox
chroot "$root" passwd --lock root >/dev/null
install -d -o 1000 -g 1000 -m 0750 "$root/workspace"
chroot --userspec=1000:1000 "$root" /usr/bin/env HOME=/home/sandbox \
  /usr/bin/python3 -m venv /workspace/.venv
install -m 0755 "$guest" "$root/usr/local/bin/likedocker-guest"
cat >"$root/etc/systemd/system/likedocker-guest.service" <<'UNIT'
[Unit]
Description=Task tool service over virtio-vsock
After=local-fs.target
[Service]
ExecStart=/usr/local/bin/likedocker-guest
Delegate=yes
NoNewPrivileges=yes
Restart=on-failure
[Install]
WantedBy=multi-user.target
UNIT
chroot "$root" systemctl enable likedocker-guest.service
printf 'sandbox\n' >"$root/etc/hostname"
printf '127.0.0.1 localhost sandbox\n::1 localhost\n' >"$root/etc/hosts"
rm -f "$root/etc/resolv.conf"
printf '# External names are resolved by the host egress proxy.\n' >"$root/etc/resolv.conf"
: >"$root/etc/machine-id"
rm -f "$root/var/lib/dbus/machine-id" "$root/var/lib/systemd/random-seed"
chroot "$root" apt-get clean
mkdir -p "$(dirname "$out")"
tmp=$(mktemp "$out.XXXXXX")
trap 'rm -f -- "$tmp"' EXIT
truncate -s 2G "$tmp"
mkfs.ext4 -q -F -d "$root" "$tmp"
chmod 0444 "$tmp"
ln "$tmp" "$out"
