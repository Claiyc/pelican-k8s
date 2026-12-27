#!/usr/bin/env bash
# Packages the Panel plugin, installs it in the Pelican Panel image and renders
# every page it touches (panel-plugin/tests/check.php), also with the gateway
# down. Needs Docker, npm, jq and zip.
#
#   hack/test-panel-plugin.sh                                     # the Panel charts/pelican-panel deploys
#   PANEL_IMAGE=ghcr.io/pelican/panel:latest hack/test-panel-plugin.sh
set -euo pipefail
cd "$(dirname "$0")/.."

PANEL_IMAGE=${PANEL_IMAGE:-ghcr.io/pelican/panel:$(sed -n 's/^appVersion: *"\(.*\)"/\1/p' charts/pelican-panel/Chart.yaml)}
WORKDIR=$(mktemp -d)
trap 'rm -rf "$WORKDIR"' EXIT
chmod 755 "$WORKDIR"

hack/package-panel-plugin.sh 0.0.0-test "$WORKDIR"
npm --prefix panel-plugin/topology-viewer test --silent
echo "Panel: $PANEL_IMAGE"

docker run --rm -i --entrypoint sh \
  -v "$WORKDIR:/dist:ro" -v "$PWD/panel-plugin/tests:/tests:ro" \
  -e APP_ENV=production -e APP_INSTALLED=true -e APP_URL=http://panel.example.com \
  -e APP_KEY="base64:$(head -c 32 /dev/urandom | base64)" \
  -e DB_CONNECTION=sqlite -e DB_DATABASE=/tmp/check.sqlite \
  -e CACHE_STORE=array -e SESSION_DRIVER=array -e QUEUE_CONNECTION=sync -e MAIL_MAILER=array \
  "$PANEL_IMAGE" -s <<'IN_PANEL'
set -eu
# Not /tests: PHP must find the Panel's files first.
cd "${PANEL_DIR:-/var/www/html}"
mkdir -p "$(dirname "$(readlink -f .env)")"
[ -e .env ] || : > "$(readlink -f .env)"
: > /tmp/check.sqlite
php /tests/check.php prepare /dist/pelican-k8s-panel-plugin-0.0.0-test.zip
# One process per scenario, four at a time, each on its own database.
php /tests/check.php list | tr '\n' '\0' | xargs -0 -n 1 -P 4 sh -c '
  db=/tmp/check.$$.sqlite
  cp /tmp/check.sqlite "$db"
  DB_DATABASE=$db php /tests/check.php "$1"' check
IN_PANEL
