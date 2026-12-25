#!/bin/sh
# Run as a file or with curl | sh. Leave the terminal available for the wizard.
set -eu

fail() {
  echo "Switchboard: $*" >&2
  exit 1
}

download() {
  curl --proto '=https' --tlsv1.2 -fsSL --retry 3 "$base/$1" -o "$tmp/$1"
}

main() {
  mode=${1-install}
  [ "$#" -le 1 ] || fail "Choose install, upgrade or repair."
  case "$mode" in
    install|upgrade|repair) ;;
    *) fail "Choose install, upgrade or repair." ;;
  esac
  command -v curl >/dev/null || fail "Install curl first."
  command -v unzip >/dev/null || fail "Install unzip first."
  if command -v sha256sum >/dev/null; then
    hash() { sha256sum; }
  elif command -v shasum >/dev/null; then
    hash() { shasum -a 256; }
  else
    fail "Install sha256sum or shasum first."
  fi
  base=https://github.com/yannelli/paseo-switchboard-hub/releases/latest/download
  tmp=$(mktemp -d "${TMPDIR:-/tmp}/switchboard.XXXXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  echo "Downloading Switchboard setup..."
  download SHA256SUMS
  expected=$(awk 'length($1)==64 && /^[0-9a-f]+  switchboard-setup\.zip$/ {print $1}' "$tmp/SHA256SUMS")
  [ "${#expected}" = 64 ] || fail "Missing or invalid Switchboard checksum."
  download switchboard-setup.zip
  actual=$(hash < "$tmp/switchboard-setup.zip")
  [ "${actual%% *}" = "$expected" ] || fail "Switchboard checksum mismatch. Setup stopped."
  unzip -q "$tmp/switchboard-setup.zip" -d "$tmp"
  SWITCHBOARD_DOWNLOAD_SHA256="$expected" sh "$tmp/switchboard/setup.sh" "$mode"
}

# macOS Bash 3.2 omits s from $- for plain curl | sh. File installs keep stdin.
case "${0##*/}:$-" in
  sh:*|bash:*|*:*s*)
    ( : </dev/tty ) 2>/dev/null || fail "Open an interactive terminal first."
    main "$@" </dev/tty
    ;;
  *) main "$@" ;;
esac
