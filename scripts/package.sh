#!/bin/sh
# Run after scripts/build.sh. Assets come from explicit paths and npm pack lists.
set -eu
cd "$(dirname "$0")/.."
out=${1:?usage: scripts/package.sh NEW_DIRECTORY PLUGIN_CHECKOUT [DISPATCH_CHECKOUT]}
plugin=${2:?pass the Switchboard plugin directory}
dispatch=${3:-}
mkdir -m 700 "$out"
out=$(cd "$out" && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
kit=$tmp/switchboard
mkdir -p "$kit"
cp setup.sh upgrade.sh repair.sh setup.command upgrade.command repair.command setup.ps1 setup.cmd upgrade.cmd repair.cmd README.md compose.yaml Dockerfile .dockerignore "$kit/"
mkdir -p "$kit/docker/data"
cp docker/data/.keep "$kit/docker/data/"
printf 'Hub %s\nPlugin %s\n' "$(git rev-parse HEAD)" "$(git -C "$plugin" rev-parse HEAD)" > "$kit/COMMITS.txt"
cmp web/device.js "$plugin/server/device.js"
pack() {
  id=$1
  repo=$2
  filename=$(cd "$repo" && npm pack --ignore-scripts --silent --pack-destination "$tmp")
  mkdir "$tmp/$id"
  tar xzf "$tmp/$filename" --strip-components=1 -C "$tmp/$id"
  test -f "$tmp/$id/paseo-plugin.json"
  (cd "$tmp" && zip -q -X -r "$out/$id.zip" "$id")
}
pack paseo-switchboard "$plugin"
cp "$plugin/pi/switchboard.ts" "$out/switchboard.ts"
cp "$out/switchboard.ts" "$kit/switchboard.ts"
mv "$tmp/paseo-switchboard" "$kit/"
if [ -n "$dispatch" ]; then
  git -C "$dispatch" rev-parse --verify HEAD | awk '{print "Dispatch " $1}' >> "$kit/COMMITS.txt"
  pack paseo-dispatch "$dispatch"
fi
for os in linux darwin windows; do
  for arch in amd64 arm64; do
    dir="dist/$os-$arch"
    file=switchboard
    if [ "$os" = windows ]; then file=switchboard.exe; fi
    test -s "$dir/$file"
    mkdir -p "$kit/$dir"
    cp "$dir/$file" "$kit/$dir/"
    if [ "$os" = windows ]; then
      (cd "$kit/$dir" && zip -q -X "$out/switchboard-windows-$arch.zip" "$file")
    else
      name=$os
      if [ "$os" = darwin ]; then name=macos; fi
      tar -czf "$out/switchboard-$name-$arch.tar.gz" -C "$kit/$dir" "$file"
    fi
  done
done
cp "$kit/COMMITS.txt" README.md scripts/upgrade-compose.py "$out/"
(cd "$kit" && zip -q -X -r "$out/switchboard-docker.zip" Dockerfile .dockerignore compose.yaml docker dist/linux-* README.md)
(cd "$tmp" && zip -q -X -r "$out/switchboard-setup.zip" switchboard)
(cd "$out" && sha256sum *.zip *.tar.gz switchboard.ts README.md COMMITS.txt upgrade-compose.py > SHA256SUMS && sha256sum -c SHA256SUMS)
