#!/bin/sh
# Linux smoke test. Pass a release directory for a real kit, or use a fake kit.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export TMPDIR="$tmp/temp files" FIXTURE="$tmp/release"
mkdir "$TMPDIR" "$FIXTURE" "$tmp/bin"
export PATH="$tmp/bin:$PATH"

cat > "$tmp/bin/curl" <<'SH'
#!/bin/sh
set -eu
while [ "$1" != -o ]; do url=$1; shift; done
cp "$FIXTURE/${url##*/}" "$2"
SH
chmod +x "$tmp/bin/curl"

shell_setup() {
  script -eqc "cat install.sh | sh ${1:+-s -- $1}" /dev/null
}
powershell_setup() {
  MODE=${1:-} pwsh -NoProfile -Command '
    $ErrorActionPreference = "Stop"
    function Invoke-WebRequest($Uri, [switch]$UseBasicParsing, $OutFile) {
        Copy-Item -LiteralPath "$env:FIXTURE/$(Split-Path -Leaf $Uri)" -Destination $OutFile
    }
    if ($env:MODE) {
        & ([scriptblock]::Create((Get-Content -Raw ./setup.ps1))) $env:MODE
    } else {
        Get-Content -Raw ./setup.ps1 | Invoke-Expression
    }
    if ($env:SWITCHBOARD_DOWNLOAD_SHA256) { throw "Download marker leaked" }
    Write-Host "Session still open"
  '
}
check_launch() {
  expected=$1
  code=$2
  shift 2
  status=0
  printf '4\n' | "$@" > "$tmp/log" 2>&1 || status=$?
  if [ "$status" -ne "$code" ] || ! grep -q "Fixture: $expected" "$tmp/log"; then
    echo "$*: expected $expected exit $code, got $status" >&2
    cat "$tmp/log" >&2
    exit 1
  fi
  [ -z "$(find "$TMPDIR" -name 'switchboard*' -print)" ]
}

check_rejected() {
  reason=$1
  shift
  if "$@" > "$tmp/log" 2>&1 || ! grep -q "$reason" "$tmp/log"; then
    echo "$*: expected failure: $reason" >&2
    cat "$tmp/log" >&2
    exit 1
  fi
}

if [ "$#" -eq 0 ]; then
  kit="$tmp/extracted kit/switchboard"
  mkdir -p "$kit/dist/linux-arm64" "$kit/dist/darwin-amd64"
  cp setup.sh upgrade.sh repair.sh setup.command upgrade.command repair.command setup.ps1 "$kit/"
  cat > "$tmp/bin/uname" <<'SH'
#!/bin/sh
case "$1" in
  -s) echo "${SYSTEM:-Linux}" ;;
  -m) if [ "${SYSTEM:-Linux}" = Darwin ]; then echo x86_64; else echo aarch64; fi ;;
esac
SH
  chmod +x "$tmp/bin/uname"
  cat > "$kit/dist/linux-arm64/switchboard" <<'SH'
#!/bin/sh
set -eu
[ "$#" -eq 2 ]
[ "$2" = "$(cd "$(dirname "$0")/../.." && pwd -P)" ]
if [ -f "$2/../switchboard-setup.zip" ]; then
  [ "$SWITCHBOARD_DOWNLOAD_SHA256" = "$(cut -d' ' -f1 "$FIXTURE/SHA256SUMS")" ]
else
  [ -z "${SWITCHBOARD_DOWNLOAD_SHA256:-}" ]
fi
IFS= read -r answer
[ "$answer" = 4 ]
echo "Fixture: $1"
exit "${FIXTURE_EXIT:-0}"
SH
  cp "$kit/dist/linux-arm64/switchboard" "$kit/dist/darwin-amd64/switchboard"
  (cd "$kit/.." && zip -qr "$FIXTURE/switchboard-setup.zip" switchboard)
  (cd "$FIXTURE" && sha256sum switchboard-setup.zip > SHA256SUMS)
  for launcher in setup upgrade repair; do
    action=$launcher
    if [ "$launcher" = setup ]; then action=install; fi
    check_launch "$action" 0 "$kit/$launcher.sh"
    SYSTEM=Darwin check_launch "$action" 0 "$kit/$launcher.command"
  done
  check_launch install 0 pwsh -NoProfile -File "$kit/setup.ps1"
  check_launch repair 0 pwsh -NoProfile -File "$kit/setup.ps1" -Mode repair
  check_launch upgrade 0 sh install.sh upgrade
  # Bash 3.2 as sh: the script pipe is exhausted but $- lacks s.
  check_launch install 0 script -eqc 'sh -c "$(cat install.sh)" /bin/sh </dev/null' /dev/null
  check_launch upgrade 0 shell_setup upgrade
  check_launch repair 0 powershell_setup repair
  export FIXTURE_EXIT=37
  check_launch repair 37 "$kit/repair.command"
  check_launch upgrade 37 pwsh -NoProfile -File "$kit/setup.ps1" upgrade
  check_launch repair 37 shell_setup repair
  check_launch upgrade 1 powershell_setup upgrade
  grep -q 'exited with code 37' "$tmp/log"
  unset FIXTURE_EXIT
  check_rejected 'Usage: setup.sh' "$kit/setup.sh" unknown
  check_rejected 'Choose install' sh install.sh unknown
  check_rejected 'Choose install' pwsh -NoProfile -File "$kit/setup.ps1" unknown
  check_rejected 'Choose install' pwsh -NoProfile -File "$kit/setup.ps1" repair extra
  check_rejected 'Choose install' pwsh -NoProfile -File "$kit/setup.ps1" -Mode
  check_rejected 'interactive terminal' setsid -w sh -s -- upgrade < install.sh
  echo 'Kit launchers and download modes passed'
  marker='Fixture: install'
else
  cp "$1/switchboard-setup.zip" "$1/SHA256SUMS" "$FIXTURE/"
  marker='Launch the installed app'
fi

check() {
  mode=$1
  for run in shell_setup powershell_setup; do
    status=0
    printf '4\n' | "$run" > "$tmp/log" 2>&1 || status=$?
    if [ "$mode" = valid ]; then
      [ "$status" -eq 0 ] && grep -q "$marker" "$tmp/log" || { cat "$tmp/log"; exit 1; }
      if [ "$run" = powershell_setup ]; then grep -q 'Session still open' "$tmp/log"; fi
    else
      [ "$status" -ne 0 ] && grep -qi "$mode" "$tmp/log" || { cat "$tmp/log"; exit 1; }
      if grep -Eq 'Choose a role|Fixture:' "$tmp/log"; then exit 1; fi
    fi
    [ -z "$(find "$TMPDIR" -name 'switchboard*' -print)" ]
    echo "$run: $mode passed"
  done
}
check valid
printf 'bad download' >> "$FIXTURE/switchboard-setup.zip"
check 'checksum mismatch'
cp "$FIXTURE/SHA256SUMS" "$tmp/duplicate"
cat "$tmp/duplicate" >> "$FIXTURE/SHA256SUMS"
check 'invalid Switchboard checksum'
