#!/usr/bin/env bash
# Contract / end-to-end suite on a throwaway kind cluster:
#   real Pelican Panel (our chart, SQLite)  <->  real gateway/operator/agent/shim
# It creates the node and a Paper server through the Panel's own services,
# waits for the install Job and the auto-start, runs test/e2e against the
# gateway, and asserts the Panel-side view (status, backups, suspension,
# deletion). Runs locally and in CI (.github/workflows/contract.yaml).
#
#   PANEL_IMAGE=ghcr.io/pelican/panel:latest hack/e2e-kind.sh   # override the Panel version
#   KEEP=1 hack/e2e-kind.sh                                     # keep the cluster afterwards
set -euo pipefail
cd "$(dirname "$0")/.."

CLUSTER=${CLUSTER:-pelican-contract}
KIND_IMAGE=${KIND_IMAGE:-kindest/node:v1.36.4}
TAG=${TAG:-contract}
PANEL_IMAGE=${PANEL_IMAGE:-}
GAME_IMAGE=${GAME_IMAGE:-ghcr.io/pelican-eggs/yolks:java_25}
# A copy of java/paper/egg-paper.yaml from pelican-eggs/minecraft at 9c122fd:
# it is test input, so only the Panel image varies between runs, and importing
# it needs no download.
EGG_FILE=${EGG_FILE:-test/contract/egg-paper.yaml}
# The Paper egg's installer refuses to run without one (PaperMC downloads API policy).
EGG_USER_AGENT=${EGG_USER_AGENT:-pelican-k8s-contract (https://github.com/Claiyc/pelican-k8s)}
KIND=${KIND:-kind}
# The address the Panel is told to reach the node on, i.e. the gateway Service.
GW_FQDN=${GW_FQDN:-pelican-k8s-gateway.pelican-system.svc}
GW_PORT=${GW_PORT:-8080}
GW_SFTP_ALIAS=${GW_SFTP_ALIAS:-pelican-k8s-gateway-sftp.pelican-system.svc}
# The Panel as the gateway and the e2e websocket Origin see it, inside the cluster.
PANEL_URL=http://pelican-panel.pelican.svc # NOSONAR: the Panel Service is plain HTTP inside the throwaway cluster
KUBECTL_BIN=${KUBECTL:-kubectl}   # e.g. KUBECTL=oc on machines without kubectl
export KUBECONFIG=${KUBECONFIG:-$HOME/.kube/kind-$CLUSTER}
kubectl() { command "$KUBECTL_BIN" "$@"; }

PHASE=
log() { PHASE=$*; printf '\n\033[1;34m== %s\033[0m\n' "$*"; }
panel() { kubectl -n pelican exec deploy/pelican-panel -- php artisan "$@"; }
# Prints the last line(s) of the output; on failure the whole output goes to
# stderr, since a caller like UUID=$(tinker ...) would otherwise swallow the exception.
tinker() {
  local out
  if ! out=$(kubectl -n pelican exec deploy/pelican-panel -- php artisan tinker --execute="$1" 2>&1); then
    printf '%s\n' "$out" >&2
    return 1
  fi
  printf '%s\n' "$out" | tail -n "${2:-1}"
}
# tinker for a statement that is safe to run again after SQLite refused it with
# "database is locked": the Panel's queue worker shares the SQLite file and can
# still hold the write lock just after a job's status changed. A refused
# statement is rolled back, so it is retried a few times.
tinker_retry_locked() {
  local out i
  for i in 1 2 3 4 5; do
    if out=$(tinker "$@" 2>&1); then printf '%s\n' "$out"; return 0; fi
    [[ "$out" == *"database is locked"* ]] || break
    echo "database is locked, retrying ($i)" >&2
    sleep 2
  done
  printf '%s\n' "$out" >&2
  return 1
}
# The Panel's view of the server state, asked from the gateway (an enum on current Panels, a string on older ones).
panel_status() { tinker '$x = App\Models\Server::find(1)->retrieveStatus(); echo $x instanceof BackedEnum ? $x->value : $x, PHP_EOL;' || true; }
cleanup() {
  local rc=$?
  local phase=${PHASE:-startup}
  if [[ $rc -ne 0 ]]; then
    # The step name reaches the nightly drift issue: a failure before the first
    # Panel -> gateway assertion is a cluster problem, not a contract change.
    [[ -n "${GITHUB_ENV:-}" ]] && echo "SUITE_PHASE=$phase" >> "$GITHUB_ENV" || true
    log "FAILED in \"$phase\" (rc=$rc): diagnostics"
    # Pods, Services and endpoints first: a Panel call that fails to connect at
    # all is answered here, not by the route table.
    kubectl -n pelican-system get pods,svc,endpointslices -o wide 2>/dev/null || true
    kubectl -n pelican get pods -o wide 2>/dev/null || true
    kubectl get gameservers -A -o yaml 2>/dev/null | sed -n '1,200p' || true
    kubectl -n pelican-servers get pods,jobs 2>/dev/null || true
    kubectl -n pelican-system logs deploy/pelican-k8s-gateway --tail=80 2>/dev/null || true
    kubectl -n pelican-system logs deploy/pelican-k8s-operator --tail=80 2>/dev/null || true
    for p in $(kubectl -n pelican-servers get pods -o name 2>/dev/null); do kubectl -n pelican-servers logs "$p" --all-containers --tail=60 2>/dev/null || true; done
  fi
  [[ -n "${PF_PIDS:-}" ]] && kill $PF_PIDS 2>/dev/null || true
  pkill -f "port-forward svc/pelican-k8s-gateway" 2>/dev/null || true
  if [[ "${KEEP:-0}" != 1 ]]; then "$KIND" delete cluster --name "$CLUSTER" >/dev/null 2>&1 || true; fi
  exit $rc
}
trap cleanup EXIT

log "kind cluster $CLUSTER ($KIND_IMAGE)"
"$KIND" delete cluster --name "$CLUSTER" >/dev/null 2>&1 || true
"$KIND" create cluster --name "$CLUSTER" --image "$KIND_IMAGE" --config hack/kind-config.yaml --wait 120s
kubectl get nodes

log "build and load images ($TAG)"
for c in shim agent gateway operator; do
  docker build -q -f "build/$c.Dockerfile" -t "pelican-k8s/$c:$TAG" --build-arg "VERSION=$TAG" . >/dev/null
done
"$KIND" load docker-image --name "$CLUSTER" pelican-k8s/shim:$TAG pelican-k8s/agent:$TAG pelican-k8s/gateway:$TAG pelican-k8s/operator:$TAG >/dev/null
docker pull -q "$GAME_IMAGE" >/dev/null && "$KIND" load docker-image --name "$CLUSTER" "$GAME_IMAGE" >/dev/null || true

log "Pelican Panel (chart, SQLite)"
kubectl create namespace pelican
PANEL_SET=(--set panel.url="$PANEL_URL" --set database.connection=sqlite --set persistence.enabled=true)
[[ -n "$PANEL_IMAGE" ]] && PANEL_SET+=(--set "image.repository=${PANEL_IMAGE%%:*}" --set "image.tag=${PANEL_IMAGE##*:}")
helm install pelican-panel charts/pelican-panel -n pelican "${PANEL_SET[@]}" --wait --timeout 10m >/dev/null
kubectl -n pelican rollout status deploy/pelican-panel --timeout=5m
until kubectl -n pelican exec deploy/pelican-panel -- curl -sf -o /dev/null http://localhost/up; do sleep 5; done
ADMIN_PW=contract-$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')
panel p:user:make --admin=1 --email=contract@example.com --username=admin --password="$ADMIN_PW" --no-interaction >/dev/null
# In the statement itself: `kubectl exec -i` can hand the pod an empty stdin.
tinker '$s = app(App\Services\Eggs\Sharing\EggImporterService::class); $e = $s->fromContent(base64_decode("'"$(base64 < "$EGG_FILE" | tr -d '\n')"'")); echo "egg ", $e->id, " ", $e->name, PHP_EOL;'
NODE_IP=$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
panel p:node:make --name=k8s --description=contract --fqdn="$GW_FQDN" --public=1 --scheme=http --proxy=0 --maintenance=0 \
  --maxMemory=16384 --overallocateMemory=0 --maxDisk=100000 --overallocateDisk=0 --maxCpu=800 --overallocateCpu=0 --uploadSize=100 \
  --daemonListeningPort="$GW_PORT" --daemonConnectingPort="$GW_PORT" --daemonSFTPPort=2022 --daemonSFTPAlias="$GW_SFTP_ALIAS" \
  --daemonBase=/var/lib/pelican/volumes --no-interaction >/dev/null
TOKEN_ID=$(panel p:node:configuration 1 2>/dev/null | awk '/^token_id:/ {print $2}')
TOKEN=$(panel p:node:configuration 1 2>/dev/null | awk '/^token:/ {print $2}')
[[ -n "$TOKEN_ID" ]] && [[ -n "$TOKEN" ]]
tinker 'foreach (range(30565, 30567) as $p) { App\Models\Allocation::firstOrCreate(["node_id" => 1, "ip" => "'"$NODE_IP"'", "port" => $p]); } echo App\Models\Allocation::count(), " allocations", PHP_EOL;'

log "pelican-k8s (chart)"
helm install pelican-k8s charts/pelican-k8s -n pelican-system --create-namespace \
  --set image.registry=pelican-k8s --set image.tag="$TAG" --set image.pullPolicy=Never \
  --set gateway.panelURL="$PANEL_URL" --set gateway.nodeTokenID="$TOKEN_ID" --set gateway.nodeToken="$TOKEN" \
  --set gateway.sftp.service.type=ClusterIP \
  --set defaultClass.spec.exposure.mode=NodePort --set "defaultClass.spec.exposure.externalIPs[0]=$NODE_IP" \
  --set defaultClass.spec.storage.storageClassName=standard --set defaultClass.spec.storage.scratch.type=EmptyDir \
  --set defaultClass.spec.imageResolution.pinDigest=false --set gateway.logLevel=debug --set operator.logLevel=debug --wait --timeout 5m >/dev/null
kubectl -n pelican-system rollout status deploy/pelican-k8s-gateway --timeout=3m
kubectl -n pelican-system rollout status deploy/pelican-k8s-operator --timeout=3m

log "Panel -> gateway: node system information"
# A rolled-out Deployment is not yet an endpoint kube-proxy has programmed, so
# the Panel's first call can be refused a second after `rollout status` returns.
# That is cluster plumbing, but it reaches the Panel as a connection error and
# reads exactly like a contract change, so wait for the path the Panel actually
# uses - its own pod's DNS, the Service, the gateway - before asking it.
for i in $(seq 1 30); do
  kubectl -n pelican exec deploy/pelican-panel -- curl -sf -o /dev/null --max-time 5 "http://$GW_FQDN:$GW_PORT/healthz" && break
  [[ "$i" = 30 ]] && { echo "the gateway is not reachable from the Panel pod at $GW_FQDN:$GW_PORT"; exit 1; }
  sleep 2
done
panel cache:clear >/dev/null
INFO=$(tinker 'echo json_encode(App\Models\Node::find(1)->systemInformation()), PHP_EOL;')
echo "$INFO"
# systemInformation() returns the daemon's payload, or {"exception": "..."} for
# anything it could not do; report which of the two failed.
if echo "$INFO" | grep -q exception; then echo "the Panel could not read the node, see the exception above"; exit 1; fi
echo "$INFO" | grep -q '"version"' || { echo "no version in the node system information: the Panel and the gateway disagree about /api/system"; exit 1; }

log "create a server through the Panel (start on completion)"
UUID=$(tinker '$a = App\Models\Allocation::whereNull("server_id")->orderBy("port")->first(); $s = app(App\Services\Servers\ServerCreationService::class)->handle(["name" => "contract", "owner_id" => 1, "egg_id" => 1, "allocation_id" => $a->id, "memory" => 1536, "disk" => 4096, "cpu" => 200, "swap" => 0, "io" => 500, "oom_killer" => true, "image" => "'"$GAME_IMAGE"'", "environment" => ["MINECRAFT_VERSION" => "latest", "SERVER_JARFILE" => "server.jar", "BUILD_NUMBER" => "latest", "USER_AGENT" => "'"$EGG_USER_AGENT"'"], "start_on_completion" => true, "skip_scripts" => false]); echo $s->uuid;')
echo "server uuid $UUID"; [[ ${#UUID} -eq 36 ]]
for i in $(seq 1 90); do
  r=$(kubectl -n pelican-servers get gameserver "gs-$UUID" -o jsonpath='{.status.phase}/{.status.install.result}/{.status.process.state}' 2>/dev/null || true)
  echo "t=$((i*10))s $r"
  case "$r" in */Succeeded/*) break;; */Failed/*) echo "install failed"; exit 1;; esac
  sleep 10
done
[[ "$(tinker 'echo App\Models\Server::find(1)->installed_at ? "installed" : "not-installed", PHP_EOL;')" = installed ]]

log "EULA + auto-start (the Paper egg exits until eula.txt is accepted)"
PF_PIDS=""
# kubectl port-forward exits when a forwarded connection is reset (the websocket test does that), so keep it in a loop.
forward() { while true; do kubectl -n pelican-system port-forward "$1" "$2" >/dev/null 2>&1 || true; sleep 1; done; }
forward svc/pelican-k8s-gateway 18080:8080 & PF_PIDS="$!"
forward svc/pelican-k8s-gateway-sftp 12022:2022 & PF_PIDS="$PF_PIDS $!"
G=http://127.0.0.1:18080
for i in $(seq 1 30); do curl -sf -o /dev/null "$G/healthz" && break; sleep 1; done
# power ACTION EXPECTED_CODE: retries while the forward reconnects, prints what the gateway answered.
power() {
  local code=000
  for i in $(seq 1 10); do
    code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "{\"action\":\"$1\"}" "$G/api/servers/$UUID/power" || true)
    [[ "$code" != 000 ]] && break; sleep 2
  done
  echo "power $1 -> $code"; [[ "$code" = "$2" ]]
}
curl -sf -o /dev/null -X POST -H "Authorization: Bearer $TOKEN" --data-binary 'eula=true' "$G/api/servers/$UUID/files/write?file=%2Feula.txt"
# A stopped server keeps its agent pod and loses its game pod once the process is offline.
game_pod_gone() {
  kubectl -n pelican-servers wait --for=delete "pod/gs-$UUID-0" --timeout=180s
  kubectl -n pelican-servers get "pod/gs-$UUID-agent-0" >/dev/null
  echo "game pod gone, agent pod kept"
}

log "test/e2e against the gateway"
(
  export PELICAN_E2E_PANEL_URL=$PANEL_URL # NOSONAR: the Panel Service is plain HTTP inside the throwaway cluster
  PELICAN_E2E_GATEWAY=$G PELICAN_E2E_TOKEN=$TOKEN PELICAN_E2E_SERVER=$UUID \
    PELICAN_E2E_SFTP=127.0.0.1:12022 PELICAN_E2E_SFTP_USER=admin PELICAN_E2E_SFTP_PASSWORD="$ADMIN_PW" \
    go test -count=1 -tags e2e ./test/e2e -v -timeout 20m
)
# The power test ends with a stop over the websocket.
game_pod_gone

log "Panel-side contract: status, backup, suspension, deletion"
power start 202
for i in $(seq 1 60); do st=$(panel_status); [[ "$st" = running ]] && break; sleep 5; done
echo "panel retrieveStatus=$st"; [[ "$st" = running ]]
an=$(kubectl -n pelican-servers get "pod/gs-$UUID-agent-0" -o jsonpath='{.spec.nodeName}')
gn=$(kubectl -n pelican-servers get "pod/gs-$UUID-0" -o jsonpath='{.spec.nodeName}')
echo "agent pod on $an, game pod on $gn"; [[ -n "$gn" && "$an" = "$gn" ]]
tinker '$s = App\Models\Server::find(1); $s->update(["backup_limit" => 3]); $b = app(App\Services\Backups\InitiateBackupService::class)->setIgnoredFiles([])->handle($s->fresh(), "contract"); echo "backup ", $b->uuid, PHP_EOL;'
for i in $(seq 1 30); do ok=$(tinker 'echo App\Models\Backup::latest("id")->first()->is_successful ? "ok" : "pending", PHP_EOL;'); [[ "$ok" = ok ]] && break; sleep 5; done
echo "backup=$ok"; [[ "$ok" = ok ]]

log "create a server from the backup (restore of another server's local backup)"
# What the admin "create from backup" page does: the restore is recorded before
# the node creates the server, which installs with skip_scripts; the Panel's
# queue worker restores the backup once the install is reported.
NEW=$(tinker '$b = App\Models\Backup::latest("id")->first(); $a = App\Models\Allocation::whereNull("server_id")->orderBy("port")->first(); $s = app(App\Services\Servers\ServerCreationService::class)->handle(["name" => "restored", "owner_id" => 1, "egg_id" => 1, "allocation_id" => $a->id, "memory" => 1024, "disk" => 4096, "cpu" => 100, "swap" => 0, "io" => 500, "oom_killer" => true, "image" => "'"$GAME_IMAGE"'", "environment" => ["MINECRAFT_VERSION" => "latest", "SERVER_JARFILE" => "server.jar", "BUILD_NUMBER" => "latest", "USER_AGENT" => "'"$EGG_USER_AGENT"'"], "start_on_completion" => false, "skip_scripts" => true], beforeDaemon: function ($s) use ($b) { app(App\Services\Backups\ServerRestoreService::class)->create($s, App\Services\Backups\RestoreSource::backup($b), false); }); echo $s->uuid;')
echo "restored server uuid $NEW"; [[ ${#NEW} -eq 36 && "$NEW" != "$UUID" ]]
for i in $(seq 1 60); do
  rs=$(tinker '$r = App\Models\ServerRestore::latest("id")->first(); echo $r->status, " ", $r->error, PHP_EOL;')
  echo "t=$((i*5))s restore=$rs"
  case "$rs" in completed*) break;; failed*) exit 1;; *) ;; esac
  sleep 5
done
[[ "$rs" == completed* ]]
# The archive came from the first server's agent: its eula.txt is in the new server.
eula=$(curl -sf -H "Authorization: Bearer $TOKEN" "$G/api/servers/$NEW/files/contents?file=%2Feula.txt")
echo "restored eula.txt: $eula"; [[ "$eula" = "eula=true" ]]
tinker_retry_locked 'app(App\Services\Servers\ServerDeletionService::class)->handle(App\Models\Server::where("uuid", "'"$NEW"'")->firstOrFail()); echo "restored server deleted", PHP_EOL;'
tinker '$s = App\Models\Server::find(1); app(App\Services\Servers\SuspensionService::class)->handle($s, App\Enums\SuspendAction::Suspend); echo "suspended", PHP_EOL;'
for i in $(seq 1 40); do st=$(panel_status); [[ "$st" = offline ]] && break; sleep 5; done
echo "after suspend=$st"; [[ "$st" = offline ]]
game_pod_gone
power start 400
tinker '$s = App\Models\Server::find(1); app(App\Services\Servers\SuspensionService::class)->handle($s, App\Enums\SuspendAction::Unsuspend); echo "unsuspended", PHP_EOL;'
tinker 'app(App\Services\Servers\ServerDeletionService::class)->handle(App\Models\Server::find(1)); echo App\Models\Server::count(), " servers left", PHP_EOL;'
for i in $(seq 1 30); do n=$(kubectl -n pelican-servers get gameservers,pvc --no-headers 2>/dev/null | wc -l); [[ "$n" = 0 ]] && break; sleep 5; done
echo "objects left=$n"; [[ "$n" = 0 ]]

log "PASS: Panel $(tinker 'echo config("app.version"), PHP_EOL;') <-> pelican-k8s $TAG"
