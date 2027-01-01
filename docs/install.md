# Installing pelican-k8s

This guide takes you from an empty cluster to a Panel that manages game
servers as Kubernetes resources.

## 1. Prerequisites

| Requirement | Notes |
|---|---|
| Kubernetes ≥ 1.33 | 1.35+ recommended. Uses `ValidatingAdmissionPolicy` and in-place pod resize (`pods/resize`) |
| StorageClass with `allowVolumeExpansion: true` | One RWO PVC per server; Panel disk changes expand it online. On multi-node clusters, network block storage lets a server start on any node; node-local storage keeps it on the volume's node |
| Ingress controller or OpenShift Router | For the gateway's HTTP API (Panel calls, websockets, signed uploads/downloads) |
| A way to expose TCP | SFTP (`NodePort`/`LoadBalancer`) and game ports (`LoadBalancer`, `NodePort` or `HostPort`) |
| A Pelican Panel | Any deployment; the `pelican-panel` chart in this repo is one option ([panel.md](panel.md)) |
| Optional: CSI snapshots | `VolumeSnapshotClass` for `SnapshotThenDelete` and scheduled snapshots |

Images are published to `ghcr.io/claiyc/pelican-k8s/{shim,agent,gateway,operator}`
and the charts to `oci://ghcr.io/claiyc/pelican-k8s/charts/{pelican-k8s,pelican-panel}`.
The images and the `pelican-k8s` chart carry the release version; `pelican-panel`
has its own chart version.

## 2. Create the node in the Panel

Admin → Nodes → Create:

| Field | Value |
|---|---|
| Name | anything |
| FQDN | `wings.example.com` (the gateway's Ingress/Route host) |
| Communicate over SSL | yes |
| Behind proxy | yes |
| Daemon port | `8080` |
| Daemon connect port | `443` |
| SFTP port | `30022` (NodePort default) or your LoadBalancer port |
| SFTP alias | address users should connect to (node IP or LB DNS name) |
| Memory / disk / CPU | the capacity you want the Panel to schedule against |

The `Configuration` tab shows `token_id` and `token`. The `remote` URL there is
the Panel URL the gateway must reach.

The Panel connects to the gateway through the same public address that
browsers use (`https://wings.example.com`), so it must be resolvable from the
Panel pod and its TLS certificate must be trusted there. For private CAs
(OpenShift's router CA, internal PKI) mount the CA into the Panel and pass it
to the gateway (see `gateway.extraCA` and the OpenShift section).

## 3. Install the chart

```bash
helm install pelican-k8s oci://ghcr.io/claiyc/pelican-k8s/charts/pelican-k8s --version 3.0.1 \
  -n pelican-system --create-namespace \
  --set gateway.panelURL=https://panel.example.com \
  --set gateway.nodeTokenID=<token_id> \
  --set gateway.nodeToken=<token> \
  --set gateway.ingress.enabled=true \
  --set gateway.ingress.host=wings.example.com \
  --set gateway.ingress.className=nginx \
  --set defaultClass.spec.storage.storageClassName=standard
```

Prefer a values file for real installs; the chart README lists every value.
Put the node token in a Secret (`gateway.existingSecret`) if the values file is
committed anywhere.

What the chart creates:

- namespace `pelican-servers` (Pod Security `baseline`, default-deny NetworkPolicy)
- CRDs `gameservers.pelican-k8s.io` and `gameserverclasses.pelican-k8s.io`
- gateway and operator Deployments with scoped RBAC, two replicas each, spread across nodes where possible, each with a PodDisruptionBudget
- ConfigMap `pelican-agent-config` (the agent's Wings `config.yml`)
- `GameServerClass/default`
- `ValidatingAdmissionPolicy` objects enforcing the restricted shape of game and agent pods and the volume allow-list of install Jobs
- PriorityClass `pelican-agent` for agent pods

### Ingress requirements

The Panel and browsers hold long connections through the gateway:

- request/read timeout of at least **16 minutes** (Panel compress/decompress calls wait up to 15)
- websocket support with long idle timeouts (console sessions last hours)
- request bodies up to the upload limit (`agent.uploadLimitMiB`, 100 MiB by default)

ingress-nginx example annotations:

```yaml
gateway:
  ingress:
    annotations:
      nginx.ingress.kubernetes.io/proxy-read-timeout: "1200"
      nginx.ingress.kubernetes.io/proxy-send-timeout: "1200"
      nginx.ingress.kubernetes.io/proxy-body-size: 100m
```

OpenShift Routes: `gateway.route.enabled=true` sets `haproxy.router.openshift.io/timeout: 16m`.

### SFTP

SFTP is plain TCP and cannot go through an HTTP ingress. The chart creates a
second Service for it:

| `gateway.sftp.service.type` | Panel node fields |
|---|---|
| `NodePort` (default, port 30022) | SFTP port `30022`, alias = a node address |
| `LoadBalancer` | SFTP port `2022`, alias = the LB address |

### Game port exposure

**Choose this before you create your first server.** Nearly every game's default
port is below the NodePort range — Minecraft 25565, ARK 7777 and 27015, Valheim
2456, Rust 28015, Palworld 8211 — so the mode decides whether your allocations
can use the port the game's own documentation tells players to use.

`LoadBalancer`, the default, works with any port and with the load balancer
of k3s (ServiceLB) or a managed cloud. On a cluster with **no** load balancer
implementation (kind, bare kubeadm, single-node OpenShift) a game Service gets
no address; after two minutes `ExposureReady` says so and names the
alternatives. Install MetalLB ([below](#metallb)) or pick another mode.

Set in the class (`defaultClass.spec.exposure.mode`):

| Mode | Use when | Panel allocations |
|---|---|---|
| `LoadBalancer` (default) | any cluster with a LB implementation (cloud, MetalLB, kube-vip) | IP = LB pool IP, any port. `loadBalancer.ipAnnotation` pins the IP (e.g. `metallb.io/loadBalancerIPs`), `sharingAnnotation` lets servers share one IP. `loadBalancer.provider: metallb` fills both in |
| `NodePort` | no load balancer available and the game's ports are negotiable | IP = a node's InternalIP or ExternalIP; under the default `externalTrafficPolicy: Local` the operator runs the game pod on that node. Ports **must be in the NodePort range** (30000–32767 by default), so a game's default port usually cannot be used |
| `HostPort` | no load balancer available and the game's ports matter | IP = a node's InternalIP or ExternalIP, any port; the operator runs the game pod on that node. Needs `serversNamespace.podSecurityLevel=privileged` and, on OpenShift, an SCC allowing host ports. Ports are node-global, so two servers cannot share one |

`/api/system/ips` (the Panel's allocation IP dropdown) returns
`gateway.externalIPs`, else the default class's `exposure.externalIPs`, else the
discovered MetalLB pool addresses (see below), else node addresses.

### MetalLB

MetalLB needs no special exposure mode: it implements `LoadBalancer`. What it
needs is that every Panel allocation uses an address MetalLB can announce,
because `loadBalancer.ipAnnotation` pins each Service to its allocation IP. An
allocation on any other address produces a Service that waits for an ingress IP
forever.

```yaml
defaultClass:
  spec:
    exposure:
      mode: LoadBalancer
      loadBalancer:
        provider: metallb     # sets the two annotation keys
gateway:
  metallb:
    discoverPools: true       # offer the pool addresses to the Panel
    poolNames: []             # [] = every pool
    maxAddresses: 256
```

With `discoverPools`, the gateway lists MetalLB's `IPAddressPool` objects and
returns their addresses from `/api/system/ips`, so the Panel's allocation form
offers only addresses MetalLB announces. Without the MetalLB CRD or the read
permission (the chart grants it only with `discoverPools`), the gateway logs
it once and uses the other sources.

Several servers can share one address on different ports: `sharingAnnotation`
(set by the provider) lets MetalLB put their Services on one IP. With the
default `externalTrafficPolicy: Local`, which keeps the players' addresses,
MetalLB only shares an IP between Services with identical selectors and
announces it from one node, so the operator gives the servers on one IP a
common selector and runs their game pods on the same node. A server that does
not fit there stays `Pending`, so under `Local` picking an allocation's IP is
picking a node; see [Planning addresses under `Local`](classes.md#planning-addresses-under-local).
To spread the servers of one IP over several
nodes instead, set `externalTrafficPolicy: Cluster`; the game servers then see
a node address instead of the player's.

## 4. Verify

```bash
kubectl -n pelican-system get pods
kubectl -n pelican-system logs deploy/pelican-k8s-gateway | head
curl -s -H "Authorization: Bearer <token>" https://wings.example.com/api/system
```

In the Panel, the node page should show the system information (version 1.0.0,
os `linux`). Add allocations to the node, create a server and watch:

```bash
kubectl -n pelican-servers get gameservers -w
kubectl -n pelican-servers get pods,pvc,svc,jobs
kubectl -n pelican-servers describe gameserver gs-<uuid>
```

The install runs as a Job (`gs-<uuid>-install-<n>`); its output streams to the
Panel console and to `logs/install/<uuid>.log` on the server volume.

The optional [Panel plugin](panel.md#9-the-pelican-k8s-plugin-optional) reports
configuration errors of this setup on the node's page.

## 5. OpenShift

Set `openshift.enabled=true`. This binds `restricted-v2` to the game and agent
ServiceAccounts and `anyuid` to the installer ServiceAccount, makes the operator
pick the namespace's UID range (`openshift.io/sa.scc.uid-range`) as the pinned
UID, and drops the seccomp profile from install pods (the `anyuid` SCC rejects
it). Use `gateway.route.enabled=true` for the API.

Router CA: OpenShift's default router certificate is signed by a cluster CA the
Panel and the gateway do not trust out of the box.

```bash
oc get secret router-ca -n openshift-ingress-operator -o jsonpath='{.data.tls\.crt}' | base64 -d > router-ca.crt
oc create configmap router-ca -n pelican-system --from-file=ca.crt=router-ca.crt
# gateway: --set gateway.extraCA.configMap=router-ca
# Panel: mount a merged bundle over /etc/ssl/certs/ca-certificates.crt (see panel.md)
```

OpenShift's CoreDNS answers on pod port 5353 behind the `:53` service; the
generated NetworkPolicies allow both.

## 6. Uninstall

`helm uninstall` removes the gateway, operator and policies, and also the
default `GameServerClass`, the PriorityClass `pelican-agent`, the agent
ConfigMap and the server ServiceAccounts, so running pods keep running but no
new pod can be created until the chart is installed again. It keeps the
servers namespace, the CRDs and every `GameServer` (and therefore the volumes).
Delete the servers in the Panel first if you want the data gone; the class
`storage.deletionPolicy` decides whether volumes are deleted, retained or
snapshotted.

## 7. GitOps (Argo CD)

Both charts render with `helm template`, so they work with Argo CD. Keep
secrets out of the values file: the node token goes into a pre-created Secret
referenced by `gateway.existingSecret`, and the Panel's `APP_KEY` into
`panel.existingSecret`. A multi-source Application pulling the chart from this
repository and the values from your config repository:

```yaml
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: pelican-k8s
  namespace: argocd
spec:
  project: default
  destination: {namespace: pelican-system, server: https://kubernetes.default.svc}
  sources:
    - repoURL: https://github.com/Claiyc/pelican-k8s.git
      path: charts/pelican-k8s
      targetRevision: v3.0.1          # a tag, or the OCI chart oci://ghcr.io/claiyc/pelican-k8s/charts/pelican-k8s
      helm:
        releaseName: pelican-k8s
        valueFiles: [$values/pelican-k8s/values.yaml]
    - repoURL: https://git.example.com/ops/gitops.git
      targetRevision: HEAD
      ref: values
  syncPolicy:
    automated: {prune: false, selfHeal: true}
    syncOptions: [CreateNamespace=false]
```

Use the default client-side apply and diff. With `ServerSideApply=true` or
`ServerSideDiff=true` on OpenShift, an Application containing a Route can stay
`Unknown` (`ComparisonError: unable to resolve parseableType for
GroupVersionKind: route.openshift.io/v1, Kind=Route`) until the Argo CD
application controller restarts.

The Argo CD controller needs, besides namespace admin in the servers and system
namespaces, cluster-scoped permissions for the CRDs, `GameServerClass`,
`ValidatingAdmissionPolicy` and `ValidatingAdmissionPolicyBinding` objects,
the PriorityClass `pelican-agent` (`agentPriorityClass`), ClusterRoles and
ClusterRoleBindings and,
because the chart's Roles and ClusterRoles grant them, `pods/resize`,
`volumesnapshots`, `leases`, `nodes`, `namespaces` and, with
`gateway.metallb.discoverPools`, MetalLB `ipaddresspools`. With
`tls.certManager.enabled` it also needs cert-manager `certificates` in the
system namespace and, because the operator's Role grants them, in the servers
namespace; without `tls.certManager.issuerRef`, also `clusterissuers` and
`certificates` in `tls.certManager.caNamespace`.
Never enable `prune` on the servers namespace: `GameServer` objects are owned
by the Panel through the gateway, not by Git.
