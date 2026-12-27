#!/usr/bin/env bash
# Packages the Panel plugin (panel-plugin/pelican-k8s) for a release:
#
#   hack/package-panel-plugin.sh X.Y.Z [DIR]     # DIR defaults to dist
#
# writes to DIR
#   pelican-k8s-panel-plugin-X.Y.Z.zip           what an admin imports in the Panel
#   pelican-k8s-panel-plugin-X.Y.Z.zip.sha256    its checksum, for sha256sum -c
#   panel-plugin-update.json                     the feed behind plugin.json's update_url
#
# X.Y.Z has no leading "v": the Panel compares it with version_compare.
set -euo pipefail

VERSION=${1:?usage: $0 X.Y.Z [DIR]}
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "not a version: $VERSION" >&2; exit 1; }
mkdir -p "${2:-dist}"
OUT=$(cd "${2:-dist}" && pwd)
cd "$(dirname "$0")/.."

NAME=pelican-k8s-panel-plugin-$VERSION.zip
WORKDIR=$(mktemp -d)
trap 'rm -rf "$WORKDIR"' EXIT

cp -R panel-plugin/pelican-k8s "$WORKDIR/"
cp LICENSE "$WORKDIR/pelican-k8s/"
jq --arg v "$VERSION" '.version = $v' panel-plugin/pelican-k8s/plugin.json > "$WORKDIR/pelican-k8s/plugin.json"

rm -f "$OUT/$NAME"
(cd "$WORKDIR" && zip -qrX "$OUT/$NAME" pelican-k8s)
(cd "$OUT" && sha256sum "$NAME" > "$NAME.sha256")

jq -n --arg v "$VERSION" --arg sha "$(cut -d' ' -f1 "$OUT/$NAME.sha256")" \
  --arg url "https://github.com/Claiyc/pelican-k8s/releases/download/v$VERSION/$NAME" \
  '{"*": {version: $v, download_url: $url, sha256: $sha}}' > "$OUT/panel-plugin-update.json"
echo "$OUT/$NAME"
