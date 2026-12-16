# GameServerClass reference

A `GameServerClass` is cluster-scoped, admin-owned policy. Every `GameServer`
references one through `spec.className` (the gateway writes the chart's
default class name). Panel settings decide *what* a server is; the class
decides *how* it runs on this cluster. Changing a class re-renders every server
using it. A stopped server has no game pod and picks a game pod change up at
its next start; a running one gets a new game pod once the process is offline.
A change to the agent pod (agent image or resources, scratch type, security)
replaces the agent pod once the process is offline and the agent has no
in-flight work.

```yaml
apiVersion: pelican-k8s.io/v1alpha1
kind: GameServerClass
metadata:
  name: default
spec:
  storage: {...}
  exposure: {...}
  network: {...}
  resources: {...}
  scheduling: {...}
  security: {...}
  install: {...}
  failover: {...}
  imageResolution: {...}
  images: {...}
```

## storage

| Field | Default | Meaning |
|---|---|---|
| `storageClassName` | cluster default | Must allow volume expansion |
| `defaultSizeGiB` | 20 | Used when the Panel `disk_space` is 0 (unlimited) |
| `overheadPercent` | 10 | PVC = `disk_space × (1 + overhead)`: room for logs, activity DB, install output |
| `scratch.type` | `Ephemeral` | `Ephemeral` (generic ephemeral volume) or `EmptyDir` for backup archives and agent temp files; part of the agent pod |
| `scratch.storageClassName` | `storageClassName` | Class of the ephemeral scratch volume |
| `scratch.sizeGiB` | 0 = PVC size | An archive can be as large as the server; a changed size applies when the agent pod is next replaced |
| `deletionPolicy` | `Delete` | `Delete`, `Retain` (PVC orphaned and labelled `pelican-k8s.io/orphaned-at`) or `SnapshotThenDelete`. The copy a failed incoming transfer leaves behind is always deleted |
| `volumeSnapshotClassName` | cluster default | `VolumeSnapshotClass` for `SnapshotThenDelete` and `snapshotSchedule` |
| `snapshotSchedule` | | Cron expression for crash-consistent `VolumeSnapshot`s per server |
| `snapshotRetain` | 7 | Scheduled snapshots kept per server |

Volumes never shrink: a smaller Panel `disk_space` sets the `DiskShrinkRefused` condition.

The volume is RWO and mounted by the agent pod and the game pod, so both run on
one node. With network block storage the pair can move between nodes from one
start to the next; with node-local storage it stays where the volume is. See
[scheduling](#scheduling).

## exposure

| Field | Default | Meaning |
|---|---|---|
| `mode` | `LoadBalancer` | `LoadBalancer`, `NodePort` or `HostPort` (see install.md). `HostPort`, and `NodePort` with `externalTrafficPolicy: Local`, run the game pod (and with it the agent pod) on the node whose InternalIP or ExternalIP is the allocation IP |
| `externalTrafficPolicy` | `Local` | `Local` keeps the players' IP addresses and ties the game pod to where traffic arrives; `Cluster` lets any node forward but hides the players' addresses. See [Local or Cluster](#local-or-cluster) |
| `loadBalancer.provider` | | `metallb` supplies the two annotation keys below; empty adds none |
| `loadBalancer.ipAnnotation` | | Annotation set to the allocation IP (`metallb.io/loadBalancerIPs`) |
| `loadBalancer.sharingAnnotation` | | Annotation allowing several Services to share an IP (MetalLB: `metallb.io/allow-shared-ip`, also set by `provider: metallb`), so servers on one IP can use different ports. Under `Local` it also groups those servers on one node; see [Planning addresses under `Local`](#planning-addresses-under-local) |
| `loadBalancer.annotations` | | Added verbatim to exposure Services. The operator records the keys it set in `pelican-k8s.io/managed-annotations` and removes only those; annotations a load balancer writes itself stay |
| `externalIPs` | | Addresses `/api/system/ips` offers the Panel for allocations. Only the default class's list is used, and only when `gateway.externalIPs` is empty |

Invariant: container port = Service port = external port = Panel allocation
port, so `SERVER_PORT` always matches what players connect to.

### Local or Cluster

`externalTrafficPolicy` decides what a node does with player traffic for a game
pod that runs elsewhere.

- **`Local`** (default): a node only delivers to game pods on itself. The packet
  reaches the game server unchanged, so it sees each player's real IP address.
  The price is placement: the address must arrive where the pod runs.
- **`Cluster`**: any node accepts the traffic and kube-proxy forwards it to the
  pod, wherever it runs. To get the replies back through the same node it
  rewrites the source address, so the game server sees a node's address for
  every player.

What the player's address is used for: IP bans and whitelists, per-IP
connection limits and rate limits, anti-cheat and geo checks, and the
addresses in server logs and the console. Under `Cluster` all of these see the
same few node addresses, so a ban on one player can lock out everyone coming
through that node. Some CNIs keep the source address under `Cluster` (Cilium
with DSR, for example); there `Cluster` loses nothing.

What each mode means per exposure mode:

| `mode` | `Local` | `Cluster` |
|---|---|---|
| `LoadBalancer` | The load balancer sends traffic only to nodes running the game pod. With a sharing annotation (`sharingAnnotation`, or `provider: metallb`), all servers on one IP run on one node, because a load balancer that announces a shared address from one node (MetalLB, kube-vip in ARP mode) only reaches the pods there; MetalLB also requires identical selectors to share a `Local` address; a running server found elsewhere (after the class or its allocation changed) is stopped and moved there, since it receives no traffic where it is; a server that does not fit there stays `Pending` | Servers on one IP spread over any nodes; the announcing node forwards to them. Nothing waits for room on a particular node |
| `NodePort` | The game pod runs on the node that owns the allocation IP (`AllocationIPNotOnNode` when none does) | Every node forwards the port, the game pod runs anywhere |
| `HostPort` | No Service; the setting has no effect | No Service; the setting has no effect |

Choose `Local` when players' addresses matter, which is most public game
servers. Choose `Cluster` when they do not matter (a private group of friends, a
LAN) or your CNI keeps them anyway, and spreading servers over nodes is worth
more. The setting can change at any time; the operator
updates the Services, and the game pods pick up new placement when they are
recreated. The exception is a server sharing its address under `Local`: it is
moved to the others' node right away.

#### Planning addresses under `Local`

With `LoadBalancer`, `Local` and a sharing annotation (`sharingAnnotation`, or
`provider: metallb`), the allocation decides
placement: the servers on one IP run on one node, the node the load balancer
announces that IP from. Kubernetes cannot spread them, and the operator never changes allocations to make room;
they stay the Panel admin's choice, because players, DNS records and firewall
rules depend on them. Each server then has two Services on its address,
`gs-<uuid>` for TCP and `gs-<uuid>-udp` for UDP (docs/compatibility.md,
"Kubernetes and OpenShift"). So plan addresses like nodes:

- Give a server its own IP when it should be free to run anywhere. A load
  balancer pool with an address per server removes the constraint entirely.
- Put servers on one IP only when they fit on one node together: their memory
  and CPU requests add up on that node.
- When a server on a shared IP does not fit, it stays `Pending`
  (`GamePodReady=False`, `Unschedulable`). Free room on that node, or move the
  server to another IP in the Panel.
- A volume bound to a node (local-path and other node-local storage) keeps a
  server on that node. A server whose volume lives elsewhere cannot join the
  others on its IP and stays `Pending`; give it its own IP instead.
- Servers whose players' addresses do not matter can use a class with
  `Cluster`, which has none of these constraints.
- The grouping is needed when the address is announced per IP (L2 or BGP, as
  MetalLB, kube-vip and Cilium do): traffic for every port lands on the
  announcing node. A load balancer that forwards each Service port to that
  Service's own nodes (cloud load balancers such as Azure's) does not need it.
  Leave `sharingAnnotation` and `provider` empty there and put any annotation it needs into
  `loadBalancer.annotations`: the Services share the IP while each server keeps
  its own selector and runs anywhere.

## network

| Field | Default | Meaning |
|---|---|---|
| `enabled` | true | Restrict the server's pods with per-server NetworkPolicies (one for the game pod, one for the agent pod). `false` makes both policies admit all traffic, which also lifts the chart's `default-deny` for these pods |
| `blockedEgressCIDRs` | `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10` | IPv4 ranges excluded from the internet egress of game and agent pods; the defaults cover the usual pod, service, node and LAN ranges. Link-local is blocked as well; `[]` blocks only link-local. DNS, the gateway remote API (agent pods), the shim port and `inClusterEgress` are separate allow rules and reach these ranges regardless. The chart's `install-jobs` policy uses the default class's list |
| `nodeCIDRs` | [] | Node addresses admitted on the agent port and the game pod's readiness port for kubelet probes on CNIs without implicit host access |
| `inClusterEgress.gameServers` | true | Game pods may reach other game pods (proxies such as Velocity) |
| `inClusterEgress.additional` | [] | `{cidr, ports}` allowances for game and agent pods (in-cluster S3, databases) |

## resources

| Field | Default | Meaning |
|---|---|---|
| `memoryOverheadPercent` | 5 | Memory limit = Panel `memory_limit` × (1 + overhead/100) |
| `cpuRequestPercentOfLimit` | 25 | CPU request as a share of the limit (overcommit) |
| `memoryRequestPercentOfLimit` | 100 | Share of `memory_limit` reserved. 100 guarantees it; lower overcommits (memory is incompressible, so an over-full node evicts rather than throttles) |
| `unlimitedMemoryMiB` | 4096 | Used when `memory_limit` is 0; the agent also reports it as `SERVER_MEMORY` |
| `unlimitedCpuPercent` | 0 | Used when `cpu_limit` is 0; 0 means no CPU limit |
| `minCpu` | 100m | Minimum CPU request of the game container, and the CPU request of install Jobs |
| `tmpSizeMiB` | 100 | `/tmp` tmpfs in the game container |
| `agent.cpu` / `agent.memory` / `agent.memoryLimit` | 10m / 64Mi / 512Mi | Agent pod resources (compress/decompress of large servers needs headroom). This is all a stopped server requests |

The game values apply to the game pod, which exists only while the server is on.
Panel `swap`, `io_weight`, `threads` and OOM-killer disable are not expressible per pod and are ignored.

## scheduling

| Field | Default | Meaning |
|---|---|---|
| `preferAgentNode` | true | The game pod prefers the node its agent pod runs on. It lands there when it fits and elsewhere when it does not, and the agent then moves to it. `false` gives the agent's node no advantage, so the agent moves more often |

The scheduler places the game pod at every start, and the agent pod follows it
to its node. While the agent has in-flight work (file transfers, remote downloads,
backups, restores, installs, incoming server transfers, active SFTP sessions) a start is bound to the agent's node
instead and waits there if the node is full. See ARCHITECTURE.md §7.7.

## security

| Field | Default | Meaning |
|---|---|---|
| `runAsUser` | 1000 | Pinned UID and GID (also `fsGroup`) of game and agent pods |
| `generatePasswdEntry` | true | Generate `/etc/passwd` and `/etc/group` with a `container` user for that UID inside the egg image |
| `useNamespaceUIDRange` | false | OpenShift: use the start of the namespace's `openshift.io/sa.scc.uid-range` instead |

## install

| Field | Default | Meaning |
|---|---|---|
| `serviceAccountName` | `pelican-installer` | Job ServiceAccount |
| `resources.cpu` / `resources.memory` | 1 / 1Gi | Job limits are `max(server, these)` like Wings' `installer_limits`; the CPU value applies only when the server has a CPU limit. Requests do not grow with the server: memory is the server's request, at most `resources.memory` when that is set; CPU is `resources.minCpu`. An install then does not wait for a share of the server's limits to be free |
| `strictExitCode` | false | `true` fails the install on a non-zero script exit code, as Wings does; `false` ignores the exit code |
| `activeDeadlineSeconds` | 3600 | Job time limit |
| `prepareTimeoutSeconds` | 600 | How long to wait for the agent to hold the install lock before failing |
| `runAsRoot` | true | Egg scripts assume root (`apt`, `chown`); the server directory is chowned to the game UID afterwards |
| `disableSeccomp` | false | Leave the seccomp profile unset on install pods (OpenShift `anyuid`) |

## failover

| Field | Default | Meaning |
|---|---|---|
| `forceDeleteAfter` | unset | Force-delete a server's pods stuck `Terminating` on a `NotReady` node after this duration (only safe with storage fencing) |

## imageResolution

The shim is the game container's entrypoint, so the operator needs the egg
image's original `ENTRYPOINT`+`CMD`:

| Field | Default | Meaning |
|---|---|---|
| `entrypointOverrides` | yolks, steamcmd and games images → `["/bin/bash", "/entrypoint.sh"]` | Glob on the image reference → argv; exact match wins, then the longest pattern |
| `registryLookup` | false | Resolve the image config from the registry with the operator's registry credentials (needs operator egress to the registry) |
| `pullSecrets` | [] | `imagePullSecrets` of agent pods, game pods and install Jobs (Secrets in the servers namespace) |
| `serverDirMounts` | {} | Glob on the image reference → extra absolute paths where the game container also mounts the server directory; exact match wins, then the longest pattern. See below |
| `pinDigest` | true | Resolve the tag to a digest (operator's registry credentials) whenever a game pod is created, which is every start from stopped; a restart reuses the pod. `~image` (Wings' never pull) disables it |

Without an override or registry lookup, an init container running the egg
image itself checks for the yolk convention (`/entrypoint.sh`, run by
`/bin/bash`, or `/bin/sh` when the image has no bash) and fails the game pod
with a clear message otherwise.

Some images keep their files somewhere other than `/home/container` and
declare that path a `VOLUME`. `itzg/minecraft-server` works out of `/data`.
The runtime gives such a path an anonymous volume of its own: what the game
writes there disappears when the game pod is replaced, and the file manager,
SFTP and backups never see it. `serverDirMounts` mounts the server directory
at those paths as well, so the image's files land in the server directory with
everything else:

```yaml
imageResolution:
  serverDirMounts:
    "docker.io/itzg/minecraft-server:*": ["/data"]
```

The glob matches the image reference as the egg gives it: an egg naming
`itzg/minecraft-server:java21` needs the pattern `itzg/minecraft-server:*`.
Each path is absolute, without `.` or `..` segments, and must not equal,
contain or lie under `/home/container`, `/pelican`, `/etc`, `/tmp`, `/proc`,
`/sys` or `/dev`; the CRD refuses others, and the operator skips them with a
`ServerDirMountRefused` event. Only the game container gets the mounts: the
install Job still writes to `/mnt/server`. A change gives each server a new
game pod once the process is offline.

Removing a path that servers already use, or going back to a pelican-k8s
version without `serverDirMounts`, takes the mount away from their next game
pod. The files stay in the server directory, but the image then writes to a
new anonymous volume again: a game such as Minecraft starts a fresh world, and
whatever it saves there is lost with the pod. Keep affected servers stopped
until the path is mounted again or their files are moved to where the image
looks for them otherwise.

## Other fields

| Field | Default | Meaning |
|---|---|---|
| `images.shim` / `images.agent` / `images.pullPolicy` | chart | pelican-k8s images of game and agent pods |
| `serviceAccountName` | `pelican-game` | Game pod ServiceAccount (`-hostport` suffix added in HostPort mode). The chart's admission policy and OpenShift SCC bindings cover only the chart's ServiceAccounts; another one must exist and escapes them |
| `agentServiceAccountName` | `pelican-agent` | Agent pod ServiceAccount (the same applies) |
| `agentConfigMap` | `pelican-agent-config` | Agent `config.yml` |
| `suspendScalesToZero` | false | Run no agent pod for a suspended server (it never has a game pod) |
| `terminationGracePeriodSeconds` | 660 | Must exceed Wings' 10-minute stop wait |
| `nodeSelector` / `tolerations` | | Applied to game pods, agent pods and install Jobs |
| `runtimeClassName` | | RuntimeClass of game pods, agent pods and install Jobs, for example a sandboxed runtime such as gVisor that puts a user-space kernel between the egg's code and the node. See [Sandboxed runtimes](#sandboxed-runtimes). A change gives each server new pods once the process is offline |
| `agentRuntimeClassName` | unset | RuntimeClass of agent pods instead of `runtimeClassName`: `""` puts them on the node's default runtime, a name on that RuntimeClass. Unset follows `runtimeClassName`. The agent runs pelican-k8s code but unpacks archives users upload |
| `priorityClassName` | | Priority class of game pods |
| `agentPriorityClassName` | `pelican-agent` | Priority class of agent pods. It must rank above the game pods', so an agent that follows its game pod to a full node can preempt lower-priority pods there when evicting some of them makes room for it; it stays `Pending` when no such set of pods exists, or when the class's `preemptionPolicy` is `Never` (chart `agentPriorityClass.preemptionPolicy`) and the node is full |

### Sandboxed runtimes

`runtimeClassName` names a Kubernetes
[RuntimeClass](https://kubernetes.io/docs/concepts/containers/runtime-class/).
For gVisor with containerd's `runsc` handler:

```yaml
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata:
  name: gvisor
handler: runsc
scheduling:
  nodeSelector:
    sandbox.example.com/gvisor: "true"   # a label on the nodes that have the handler
overhead:
  podFixed:
    cpu: 100m
    memory: 64Mi
```

- Kubernetes adds the RuntimeClass's `scheduling` to every pod that names it,
  so the pods only land on nodes that have the handler. Without it, the
  handler must be installed on every node the class's pods can run on: a pod
  on a node without it stays in `ContainerCreating`.
- `overhead` counts towards node capacity and ResourceQuotas for every pod.
  A running server has two pods, the game pod and the agent pod, so it pays
  the overhead twice.
- If the RuntimeClass does not exist, the API server rejects the pods. The
  operator then sets the GameServer's `RuntimeClassReady` condition to `False`
  (reason `NotFound`) and records a `RuntimeClassNotFound` event; the game and
  agent StatefulSets show `FailedCreate` events, and an install Job creates no
  pod and fails at `install.activeDeadlineSeconds`. The condition turns `True`
  within about 30 seconds of the RuntimeClass being created.
- gVisor gives the containers no cgroup hierarchy, so the shim takes the
  Panel's memory, CPU and disk figures from the game container's processes in
  `/proc`.
- Run gVisor classes on nodes without swap. runsc leaves a sandbox's swap
  unlimited (`memory.swap.max` of its cgroups stays `max`), so on a node with
  swap a pod swaps past its memory limit instead of being stopped at it. The
  pod's `memory.max` itself is set as usual.
- On a node without swap, a game that exceeds its memory limit gets the whole
  sandbox OOM-killed: the game container restarts with `OOMKilled`, which the
  GameServer's `status.process.lastExit` reports, as under runc.
- A raised memory limit applies to a running game in place, as under runc,
  although `MemTotal` inside the sandbox keeps its size from boot. The memory
  limit the shim reports to Wings comes from `MemTotal`, so it shows the old
  value until the game pod is recreated.
- gVisor costs most on system calls and storage: in the placement suite's
  rough timings on a CI runner, a loop of one-byte reads and writes takes about
  20 times as long as under runc, writing and syncing a file on the server
  volume about 10 times, and computation without system calls about the same.
  `TestRuntimePerformance` logs these timings for both runtimes.
- The pods' `RuntimeDefault` seccomp profile is applied inside a gVisor sandbox
  only when `runsc` runs with `--oci-seccomp`. The sandbox is the stronger
  boundary either way.

## Multiple classes

Point servers at another class by editing `spec.className` on the `GameServer`
(the gateway only sets it on creation). Typical uses: a class per storage tier,
a `HostPort` class for a few fixed ports, a class with `snapshotSchedule` for
production servers, or a class that reserves less memory for servers that are
mostly idle.

The chart creates more classes from `extraClasses` in the values, keyed by
name. Each is the default class with some fields changed: `defaultClass.spec`
deep-merged with the entry, where maps merge and lists and scalars (`false` and
`0` included) replace. The chart sets `images`, `agentConfigMap`, the
ServiceAccounts and `agentPriorityClassName` on these as on the default class,
so they follow every upgrade and every change to `defaultClass.spec`:

```yaml
extraClasses:
  burst:        # mostly idle servers: reserve 30% of the memory limit
    resources:
      memoryRequestPercentOfLimit: 30
```

A server in `burst` keeps its Panel memory limit, so it can grow to it when
players arrive, but the scheduler only counts 30% of it: an over-full node then
evicts rather than throttles (memory is incompressible). Moving a running
server between classes that differ only in how the game container's CPU and
memory are computed, like `burst` and the default class, resizes its game pod
in place (`ResizePending` while the node can't fit it yet). A change that
removes a limit (`unlimitedCpuPercent: 0` for a server without a Panel CPU
limit), a different `tmpSizeMiB` or `agent.*`, or any other difference in the
pods gives it a new pod once the process is offline. A difference that doesn't
reach the pods, like `snapshotSchedule`, applies without one.

A class can also be created by hand (`kubectl apply`). The chart fills
`images`, `agentConfigMap`, the ServiceAccounts and `agentPriorityClassName`
into the classes it renders only (these fields cannot be set under
`defaultClass.spec` or `extraClasses`). A class you create yourself has no `images`
and no `entrypointOverrides`: copy both from the default class
(`kubectl get gameserverclass default -o yaml`), and update `images` after
every chart upgrade. Set `agentPriorityClassName` when
`agentPriorityClass.name` is not `pelican-agent`.
