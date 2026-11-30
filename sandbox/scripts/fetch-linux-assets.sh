#!/usr/bin/env bash
set -euo pipefail
if [[ $# != 2 || ( $1 != arm64 && $1 != amd64 ) ]]; then
  echo "usage: $0 arm64|amd64 CACHE_DIR" >&2
  exit 2
fi
arch=$1
cache=$2
mkdir -p "$cache"
work=$(mktemp -d "$cache/.fetch-XXXXXX")
trap 'rm -rf -- "$work"' EXIT
verify() {
  local hash
  if command -v sha256sum >/dev/null; then
    hash=$(sha256sum < "$2")
  else
    hash=$(shasum -a 256 < "$2")
  fi
  [[ ${hash%% *} == "$1" ]]
}
while read -r target name checksum url; do
  [[ $target == "$arch" ]] || continue
  if [[ -f $cache/$name ]] && verify "$checksum" "$cache/$name"; then continue; fi
  curl -fLsS --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 15 --max-time 600 "$url" -o "$work/$name"
  verify "$checksum" "$work/$name" || { echo "SHA-256 mismatch: $arch/$name" >&2; exit 1; }
  mv "$work/$name" "$cache/$name"
done < "$(dirname "$0")/linux-assets.lock"
