#!/bin/sh
# Linux smoke test. Use a real local kit and stub only the download.
set -eu
cd "$(dirname "$0")/.."
release=${1:?pass a release directory}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export TMPDIR="$tmp/temp files" FIXTURE="$tmp/release"
mkdir "$TMPDIR" "$FIXTURE" "$tmp/bin"
cp "$release/switchboard-setup.zip" "$release/SHA256SUMS" "$FIXTURE/"
export PATH="$tmp/bin:$PATH"

cat > "$tmp/bin/curl" <<'SH'
#!/bin/sh
set -eu
while [ "$1" != -o ]; do url=$1; shift; done
cp "$FIXTURE/${url##*/}" "$2"
SH
chmod +x "$tmp/bin/curl"

shell_setup() {
  printf '4\n' | script -eqc 'cat install.sh | sh' /dev/null
}
powershell_setup() {
  printf '4\n' | pwsh -NoProfile -Command '
    $ErrorActionPreference = "Stop"
    function Invoke-WebRequest($Uri, [switch]$UseBasicParsing, $OutFile) {
        Copy-Item -LiteralPath "$env:FIXTURE/$(Split-Path -Leaf $Uri)" -Destination $OutFile
    }
    Get-Content -Raw ./setup.ps1 | Invoke-Expression
    Write-Host "Session still open"
  '
}
check() {
  mode=$1
  for run in shell_setup powershell_setup; do
    status=0
    "$run" > "$tmp/log" 2>&1 || status=$?
    if [ "$mode" = valid ]; then
      [ "$status" -eq 0 ] && grep -q 'Launch the installed app' "$tmp/log" || { cat "$tmp/log"; exit 1; }
      if [ "$run" = powershell_setup ]; then grep -q 'Session still open' "$tmp/log"; fi
    else
      [ "$status" -ne 0 ] && grep -qi "$mode" "$tmp/log" || { cat "$tmp/log"; exit 1; }
      if grep -q 'Choose a role' "$tmp/log"; then exit 1; fi
    fi
    [ -z "$(find "$TMPDIR" -name 'switchboard*' -print)" ]
    echo "$run: $mode passed"
  done
}
check valid
printf 'bad download' >> "$FIXTURE/switchboard-setup.zip"
check 'checksum mismatch'
cat "$release/SHA256SUMS" >> "$FIXTURE/SHA256SUMS"
check 'invalid Switchboard checksum'
