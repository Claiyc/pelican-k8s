#!/usr/bin/env bash
# Live placement suite (test/placement) on a throwaway kind cluster with one
# control-plane node and three workers: pelican-k8s built from the working
# tree, the fake Panel (test/fakepanel/cmd/fakepanel) and a shell egg
# (test/placement/egg). Volumes come from the local-path provisioner in shared
# mode, so they carry no node affinity and the pod pair can move between
# nodes. Runs locally and in CI (.github/workflows/placement.yaml).
#
#   KEEP=1 hack/e2e-placement.sh          # keep the cluster afterwards
#   RUN=TestDrain hack/e2e-placement.sh   # one scenario
#   TLS=false hack/e2e-placement.sh       # without tls.enabled (on by default here)
#   RUNTIME=gvisor hack/e2e-placement.sh  # game pods, agent pods and install Jobs under gVisor
set -euo pipefail
cd "$(dirname "$0")/.."

CLUSTER=${CLUSTER:-pelican-placement}
KIND_IMAGE=${KIND_IMAGE:-kindest/node:v1.36.4}
TAG=${TAG:-placement}
KIND=${KIND:-kind}
RUN=${RUN:-.}
# runc (the node default) or gvisor: with gvisor the workers get runsc from a
# pinned gVisor release, a RuntimeClass "gvisor" points at it and the default
# class uses it (docs/classes.md, "Sandboxed runtimes").
RUNTIME=${RUNTIME:-runc}
GVISOR_RELEASE=20261130.0
# The install image of test/placement, already pulled from a registry there.
SMOKE_IMAGE=busybox:1.37.0@sha256:bdf57e528e45e4433820e045b29b4597825a1c9e38353532d90a01445013f82e
GVISOR_SHA512=8f8f9763dc3dc7df0962ad1cd694d06542154f9b56bfc5d385d94efb698a55e5bef9835841840f173725c3a8f029c33d786f6902225dbd05edeb5984fa2c2a55
TOKEN_ID=placement
TOKEN=placement-$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')
EGG=pelican-k8s/placement-egg:$TAG
# The host directory the workers share, and the kind config that mounts it.
SHARED=$(mktemp -d)
KIND_CONFIG=$(mktemp)
GVISOR_DIR=
export KUBECONFIG=${KUBECONFIG:-$HOME/.kube/kind-$CLUSTER}

PHASE=
log() { PHASE=$*; printf '\n\033[1;34m== %s\033[0m\n' "$*"; }
cleanup() {
  local rc=$?
  if [[ $rc -ne 0 ]]; then
    log "FAILED in \"${PHASE:-startup}\" (rc=$rc): diagnostics"
    kubectl get nodes -o wide 2>/dev/null || true
    kubectl -n pelican-system get pods -o wide 2>/dev/null || true
    kubectl -n pelican-servers get pods,pvc,statefulsets -o wide 2>/dev/null || true
    kubectl get pv 2>/dev/null || true
    kubectl -n pelican-servers get events --sort-by=.lastTimestamp 2>/dev/null | tail -60 || true
    kubectl -n pelican-system logs deploy/pelican-k8s-gateway --tail=100 2>/dev/null || true
    kubectl -n pelican-system logs deploy/pelican-k8s-operator --tail=150 2>/dev/null || true
    kubectl -n pelican logs deploy/fakepanel --tail=40 2>/dev/null || true
    kubectl -n local-path-storage logs deploy/local-path-provisioner --tail=40 2>/dev/null || true
    if [[ "$RUNTIME" == gvisor ]]; then
      for n in $("$KIND" get nodes --name "$CLUSTER" 2>/dev/null); do
        echo "--- $n: containerd and runsc"
        docker exec "$n" sh -c 'journalctl -u containerd --no-pager 2>/dev/null | grep -iE "runsc|error" | tail -20
          for f in $(ls -t /var/log/runsc/*/* 2>/dev/null | head -8); do echo "== $f"; grep -iE "warn|error|fatal|panic" "$f" | tail -15; done' 2>/dev/null || true
      done
    fi
  fi
  [[ -n "${PF_PIDS:-}" ]] && kill $PF_PIDS 2>/dev/null || true
  pkill -f "port-forward svc/pelican-k8s-gateway" 2>/dev/null || true
  pkill -f "port-forward svc/fakepanel" 2>/dev/null || true
  if [[ "${KEEP:-0}" != 1 ]]; then "$KIND" delete cluster --name "$CLUSTER" >/dev/null 2>&1 || true; fi
  rm -f "$KIND_CONFIG"
  # A kept cluster's workers still mount runsc and its helpers from GVISOR_DIR.
  if [[ -n "$GVISOR_DIR" ]]; then
    if [[ "${KEEP:-0}" == 1 ]]; then echo "gVisor binaries of the kept cluster: $GVISOR_DIR"; else rm -rf "$GVISOR_DIR"; fi
  fi
  exit $rc
}
trap cleanup EXIT

sed "s|SHARED_DIR|$SHARED|" hack/kind-placement.yaml >"$KIND_CONFIG"
case "$RUNTIME" in
  runc) ;;
  gvisor)
    log "gVisor $GVISOR_RELEASE for the workers"
    GVISOR_DIR=$(mktemp -d)
    curl --proto =https --proto-redir =https -fsSL -o "$GVISOR_DIR/gvisor.tar.bz2" "https://storage.googleapis.com/gvisor/releases/release/$GVISOR_RELEASE/x86_64/gvisor.tar.bz2"
    echo "$GVISOR_SHA512  $GVISOR_DIR/gvisor.tar.bz2" | sha512sum -c -
    # runsc starts the sentry and its other helpers from gvisor-bin/ next to
    # its own binary, so the workers mount that directory too.
    tar -xjf "$GVISOR_DIR/gvisor.tar.bz2" -C "$GVISOR_DIR" runsc containerd-shim-runsc-v1 gvisor-bin
    # kind's containerd puts pods in systemd cgroups (SystemdCgroup = true);
    # runsc must read the cgroup paths kubelet passes the same way. Debug logs
    # stay on the node for the failure diagnostics.
    cat >"$GVISOR_DIR/runsc.toml" <<'TOML'
[runsc_config]
  systemd-cgroup = "true"
  debug = "true"
  debug-log = "/var/log/runsc/%ID%/"
TOML
    # Every worker mounts the binaries, their helpers and the runsc config; containerd learns
    # the runsc handler from the patch (kind's config is format version 2).
    awk -v d="$GVISOR_DIR" '{ print } /containerPath: \/var\/local-path-shared/ {
      print "      - hostPath: " d "/runsc"; print "        containerPath: /usr/local/bin/runsc"; print "        readOnly: true"
      print "      - hostPath: " d "/containerd-shim-runsc-v1"; print "        containerPath: /usr/local/bin/containerd-shim-runsc-v1"; print "        readOnly: true"
      print "      - hostPath: " d "/gvisor-bin"; print "        containerPath: /usr/local/bin/gvisor-bin"; print "        readOnly: true"
      print "      - hostPath: " d "/runsc.toml"; print "        containerPath: /etc/containerd/runsc.toml"; print "        readOnly: true"
    }' "$KIND_CONFIG" >"$KIND_CONFIG.new" && mv "$KIND_CONFIG.new" "$KIND_CONFIG"
    cat >>"$KIND_CONFIG" <<'YAML'
containerdConfigPatches:
  - |-
    [plugins."io.containerd.grpc.v1.cri".containerd.runtimes.runsc]
      runtime_type = "io.containerd.runsc.v1"
    [plugins."io.containerd.grpc.v1.cri".containerd.runtimes.runsc.options]
      TypeUrl = "io.containerd.runsc.v1.options"
      ConfigPath = "/etc/containerd/runsc.toml"
YAML
    ;;
  *) echo "RUNTIME must be runc or gvisor, not $RUNTIME" >&2; exit 2 ;;
esac

log "kind cluster $CLUSTER ($KIND_IMAGE, three workers, runtime $RUNTIME)"
"$KIND" delete cluster --name "$CLUSTER" >/dev/null 2>&1 || true
"$KIND" create cluster --name "$CLUSTER" --image "$KIND_IMAGE" --config "$KIND_CONFIG" --wait 180s
kubectl get nodes -o wide

log "storage without node affinity (local-path shared mode)"
# nodePathMap and sharedFileSystemPath exclude each other; with the latter
# every volume is a directory under the mount all workers share.
kubectl -n local-path-storage patch configmap local-path-config --type merge \
  -p '{"data":{"config.json":"{\"sharedFileSystemPath\":\"/var/local-path-shared\"}"}}'
kubectl -n local-path-storage rollout restart deploy/local-path-provisioner
kubectl -n local-path-storage rollout status deploy/local-path-provisioner --timeout=2m

if [[ "$RUNTIME" == gvisor ]]; then
  log "RuntimeClass gvisor and a smoke pod"
  kubectl apply -f - <<YAML
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata: {name: gvisor}
handler: runsc
YAML
  # Fails fast, before the images are built, when runsc does not start pods.
  # gVisor's kernel log begins with "Starting gVisor...".
  kubectl run gvisor-smoke --restart=Never --image="$SMOKE_IMAGE" --overrides='{"apiVersion":"v1","spec":{"runtimeClassName":"gvisor"}}' -- dmesg
  if ! kubectl wait --for=jsonpath='{.status.phase}'=Succeeded pod/gvisor-smoke --timeout=3m; then
    kubectl describe pod gvisor-smoke || true
    exit 1
  fi
  kubectl logs gvisor-smoke | tee /dev/stderr | grep -q gVisor
  kubectl delete pod gvisor-smoke --wait=false

  # Where the node puts a sandbox's memory: a pod limited to 64 MiB fills
  # 96 MiB, and the sandbox processes' cgroups and their memory.max are
  # printed. Diagnostics only: it does not fail the run.
  log "gVisor memory limit on the node (diagnostics)"
  kubectl apply -f - <<YAML
apiVersion: v1
kind: Pod
metadata: {name: gvisor-mem}
spec:
  runtimeClassName: gvisor
  restartPolicy: Never
  containers:
    - name: c
      image: $SMOKE_IMAGE
      command: [sh, -c, 'sleep 5; echo "filling 96M"; if dd if=/dev/urandom of=/dev/null bs=96M count=1 iflag=fullblock 2>/dev/null; then echo "96M ok"; else echo "96M failed"; fi; sleep 60']
      resources: {limits: {memory: 64Mi}, requests: {memory: 64Mi}}
YAML
  kubectl wait --for=condition=Ready pod/gvisor-mem --timeout=2m || true
  node=$(kubectl get pod gvisor-mem -o jsonpath='{.spec.nodeName}')
  uid=$(kubectl get pod gvisor-mem -o jsonpath='{.metadata.uid}')
  # Samples over 30 s, while the pod fills its buffer: the limits and usage,
  # swap included, of the pod's cgroup and of the cgroups of the sandbox
  # processes, and the node's swap.
  docker exec "$node" sh -c '
    echo "node swap:"; cat /proc/swaps
    u=$(echo "$1" | tr - _)
    dirs=$(find /sys/fs/cgroup -type d \( -name "*pod$u*" -o -name "*pod$1*" \) 2>/dev/null)
    for p in $(pgrep -f "runsc-sandbox" 2>/dev/null); do
      dirs="$dirs /sys/fs/cgroup$(cut -d: -f3 /proc/$p/cgroup)"
    done
    for i in 0 1 2 3; do
      echo "--- t=$((i * 10))s"
      for d in $(echo $dirs | tr " " "\n" | sort -u); do
        echo "${d##*/}: max=$(cat $d/memory.max 2>/dev/null) swap.max=$(cat $d/memory.swap.max 2>/dev/null) current=$(cat $d/memory.current 2>/dev/null) swap.current=$(cat $d/memory.swap.current 2>/dev/null) events=[$(cat $d/memory.events 2>/dev/null | tr "\n" " ")]"
      done
      sleep 10
    done' _ "$uid" || true
  kubectl logs gvisor-mem || true
  kubectl get pod gvisor-mem -o jsonpath='{.status.phase} {.status.containerStatuses[0].state} {.status.containerStatuses[0].lastState}{"\n"}' || true
  kubectl delete pod gvisor-mem --wait=false
  if [[ "${DIAG_ONLY:-0}" == 1 ]]; then log "DIAG_ONLY: stopping after the diagnostics"; exit 0; fi
fi

log "build and load images ($TAG)"
for c in shim agent gateway operator; do
  docker build -q -f "build/$c.Dockerfile" -t "pelican-k8s/$c:$TAG" --build-arg "VERSION=$TAG" . >/dev/null
done
docker build -q -f test/placement/fakepanel.Dockerfile -t "pelican-k8s/fakepanel:$TAG" . >/dev/null
docker build -q -t "$EGG" test/placement/egg >/dev/null
"$KIND" load docker-image --name "$CLUSTER" pelican-k8s/shim:$TAG pelican-k8s/agent:$TAG pelican-k8s/gateway:$TAG pelican-k8s/operator:$TAG pelican-k8s/fakepanel:$TAG "$EGG" >/dev/null

log "fake Panel"
kubectl create namespace pelican
kubectl -n pelican apply -f - <<YAML
apiVersion: apps/v1
kind: Deployment
metadata: {name: fakepanel}
spec:
  selector: {matchLabels: {app: fakepanel}}
  template:
    metadata: {labels: {app: fakepanel}}
    spec:
      containers:
        - name: fakepanel
          image: pelican-k8s/fakepanel:$TAG
          imagePullPolicy: Never
          env:
            - {name: FAKEPANEL_TOKEN_ID, value: "$TOKEN_ID"}
            - {name: FAKEPANEL_TOKEN, value: "$TOKEN"}
          ports: [{containerPort: 8080}]
          readinessProbe: {httpGet: {path: /healthz, port: 8080}}
---
apiVersion: v1
kind: Service
metadata: {name: fakepanel}
spec:
  selector: {app: fakepanel}
  ports: [{port: 80, targetPort: 8080}]
YAML
kubectl -n pelican rollout status deploy/fakepanel --timeout=2m

log "pelican-k8s (chart)"
CHART_ARGS=(
  --set image.registry=pelican-k8s --set image.tag="$TAG" --set image.pullPolicy=Never
  --set gateway.panelURL=http://fakepanel.pelican.svc # NOSONAR: the fake Panel is plain HTTP inside the throwaway cluster
  --set gateway.nodeTokenID="$TOKEN_ID" --set gateway.nodeToken="$TOKEN"
  --set gateway.sftp.service.type=ClusterIP
  --set defaultClass.spec.exposure.mode=NodePort
  --set defaultClass.spec.storage.storageClassName=standard --set defaultClass.spec.storage.scratch.type=EmptyDir
  --set defaultClass.spec.imageResolution.pinDigest=false --set defaultClass.spec.terminationGracePeriodSeconds=30
  --set tls.enabled="${TLS:-true}"
  --set gateway.logLevel=debug --set operator.logLevel=debug
)
[[ "$RUNTIME" == gvisor ]] && CHART_ARGS+=(--set defaultClass.spec.runtimeClassName=gvisor)
helm install pelican-k8s charts/pelican-k8s -n pelican-system --create-namespace "${CHART_ARGS[@]}" --wait --timeout 5m >/dev/null # NOSONAR: as above
kubectl -n pelican-system rollout status deploy/pelican-k8s-gateway --timeout=3m
kubectl -n pelican-system rollout status deploy/pelican-k8s-operator --timeout=3m

log "test/placement"
PF_PIDS=""
# kubectl port-forward exits when a forwarded connection is reset, so keep it in a loop.
forward() { while true; do kubectl -n "$1" port-forward "$2" "$3" >/dev/null 2>&1 || true; sleep 1; done; }
forward pelican-system svc/pelican-k8s-gateway 18080:8080 & PF_PIDS="$!"
forward pelican svc/fakepanel 18090:80 & PF_PIDS="$PF_PIDS $!"
for i in $(seq 1 30); do curl -sf -o /dev/null http://127.0.0.1:18080/healthz && curl -sf -o /dev/null http://127.0.0.1:18090/healthz && break; sleep 1; done
PELICAN_PLACEMENT_GATEWAY=http://127.0.0.1:18080 PELICAN_PLACEMENT_TOKEN="$TOKEN" \
  PELICAN_PLACEMENT_PANEL=http://127.0.0.1:18090 PELICAN_PLACEMENT_EGG="$EGG" PELICAN_PLACEMENT_RUNTIME="$RUNTIME" \
  go test -count=1 -tags placement ./test/placement -v -timeout 75m -run "$RUN"

log "PASS"
