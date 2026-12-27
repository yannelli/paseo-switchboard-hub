#!/bin/sh
# Tags a hub release and the Switchboard plugin with the same version. The plugin tag is pushed
# first so the hub Release workflow bundles it; the plugin workflow waits for the hub release.
set -eu
cd "$(dirname "$0")/.."
version=${1:?usage: scripts/release.sh X.Y.Z [PLUGIN_CHECKOUT]}
plugin=${2:-../paseo-switchboard}
if ! echo "$version" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'; then
  echo "Expected a stable version like 1.2.3." >&2
  exit 1
fi
for repo in . "$plugin"; do
  if [ "$(git -C "$repo" rev-parse --abbrev-ref HEAD)" != main ] || [ -n "$(git -C "$repo" status --porcelain)" ]; then
    echo "$repo must be a clean main checkout." >&2
    exit 1
  fi
  git -C "$repo" pull -q --ff-only
done
cmp web/device.js "$plugin/server/device.js"
(cd "$plugin" && npm version "$version")
sed -i.bak "s/^const Version = \".*\"$/const Version = \"$version\"/" internal/hub/store.go
rm internal/hub/store.go.bak
git commit -q -m "chore(release): Prepare Hub $version" internal/hub/store.go
git tag "v$version"
git -C "$plugin" push -q origin main "v$version"
git push -q origin main "v$version"
echo "Tagged v$version. GitHub Actions publishes the hub, then the plugin."
