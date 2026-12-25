#!/bin/sh
set -eu
usage() {
  echo "Usage: setup.sh [install|upgrade|repair]" >&2
  exit 1
}
mode=${1-install}
[ "$#" -le 1 ] || usage
case "$mode" in
  install|upgrade|repair) ;;
  *) usage ;;
esac
root=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "Use setup.ps1 on Windows." >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "Use an x64 or ARM64 computer." >&2; exit 1 ;;
esac
exe="$root/dist/$os-$arch/switchboard"
if [ ! -f "$exe" ]; then
  echo "Extract the full setup ZIP or run scripts/build.sh first." >&2
  exit 1
fi
[ -x "$exe" ] || chmod u+x "$exe"
exec "$exe" "$mode" "$root"
