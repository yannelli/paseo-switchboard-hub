#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export CGO_ENABLED=0
go mod verify
for GOOS in linux darwin windows; do
  for GOARCH in arm64 amd64; do
    export GOOS GOARCH
    file=switchboard
    if [ "$GOOS" = windows ]; then file=switchboard.exe; fi
    dest=dist/$GOOS-$GOARCH
    mkdir -p "$dest"
    go build -buildvcs=false -trimpath -ldflags='-s -w' -o "$dest/$file" .
    echo "$dest/$file"
  done
done
