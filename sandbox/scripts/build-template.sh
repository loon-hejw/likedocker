#!/usr/bin/env bash
# Build on Linux of the guest architecture. The template contains no host mounts or credentials.
set -euo pipefail
if (( $# != 2 )); then echo "usage: $0 GUEST_BINARY NEW_TEMPLATE.ext4" >&2; exit 2; fi
guest=$(realpath "$1"); out=$(realpath -m "$2")
if [[ -e "$out" ]]; then echo "template already exists: $out" >&2; exit 1; fi
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
root=$work/root
debootstrap --force-check-gpg --variant=minbase --include=ca-certificates \
  bookworm "$root" https://deb.debian.org/debian
# apt resolves the virtual packages used by Debian's npm package.
printf '#!/bin/sh\nexit 101\n' >"$root/usr/sbin/policy-rc.d"
chmod 0755 "$root/usr/sbin/policy-rc.d"
chroot "$root" apt-get -qq update
chroot "$root" env DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends \
  systemd-sysv udev bash git curl python3 python3-venv nodejs npm iproute2
rm "$root/usr/sbin/policy-rc.d"
bash "$(dirname "$0")/pack-template.sh" "$root" "$guest" "$out"
