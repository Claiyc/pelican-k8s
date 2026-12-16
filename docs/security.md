# Security

## Credentials

| Credential | Held by | Never in |
|---|---|---|
| Node daemon token (`token_id.token`) | Gateway (Secret in the system namespace) | agents, game pods, install Jobs, operator |
| Per-agent Wings token (`gs-<uuid>-agent`) | agent pod env; read by gateway and operator | game pod, install Jobs, CR |
| Shim token (`gs-<uuid>-shim`) | agent pod and shim env (the shim is non-dumpable) | game process, install Jobs, CR |
| Gateway SSH host key (`pelican-gateway-sftp-hostkey`) | gateway | pods |
| Egg variables (`gs-<uuid>-env`) | gateway (served to the agent), install Job `envFrom`, game process env | CR spec, ConfigMaps |
| Panel S3 credentials | Panel | agents (presigned URLs only) |

The node token signs every browser JWT for every server on the node. The
gateway verifies those JWTs and re-signs the same claims with the agent token
of the target server, so a compromised agent can only mint tokens for its own
server, and Wings' own scope, expiry, denylist and (for uploads) one-time-use
checks run in the agent.

## Pod security

Every server has an agent pod, which runs Wings and holds the server's tokens,
and, while it is on, a game pod, which runs the egg's code. The two share only
the server's volume; the game pod mounts just the server directory of it and
a read-only machine-id file.

Agent pods and game pods satisfy the `restricted` Pod Security Standard (in
`HostPort` mode the game pod additionally uses host ports, which needs a
`privileged` namespace; everything else stays as below): non-root pinned UID,
`fsGroup`, all capabilities dropped, `RuntimeDefault` seccomp, read-only root
filesystem, no host namespaces, no service account token. Because install
Jobs need root in the same namespace, the namespace is labelled `baseline` and
the restricted shape of game and agent pods is enforced by a `ValidatingAdmissionPolicy`
bound to their ServiceAccounts; a second policy limits install pods to PVC,
ConfigMap and emptyDir volumes and forbids host ports, added capabilities and
privilege escalation. A third denies `kubectl exec` into game pods, whose
processes would carry the shim token where the game process can read it;
`kubectl debug --target=game` is the way in (docs/operations.md). Admission
does not see exec sent to the kubelet directly (`nodes/proxy`), which only
cluster administrators should be able to use.

On OpenShift the same split maps to SCCs (`restricted-v2` for game and agent
pods with the namespace UID range, `anyuid` for the installer).

## Network

- The servers namespace has a default-deny policy for ingress and egress.
- Each game pod gets a policy allowing its allocation ports from anywhere,
  DNS, the shim port of its own agent pod, egress to `0.0.0.0/0` except
  link-local and the ranges in `network.blockedEgressCIDRs` (by default the
  private and shared ranges `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` and
  `100.64.0.0/10`, which cover the usual pod, service, node and LAN ranges),
  and the in-cluster allowances of the class.
- Each agent pod gets a policy allowing its HTTP and SFTP ports from the
  gateway and operator only (and its HTTP port from `network.nodeCIDRs`, for
  the kubelet's probes), its shim port from its own game pod only, DNS,
  the gateway's remote API port, the same internet egress and the class's
  additional in-cluster allowances.
- Install Jobs get DNS and internet egress outside the default class's
  blocked ranges, without the in-cluster allowances.
- With `tls.enabled: true` every hop between the components is TLS 1.3 from an
  internal CA the operator keeps: gateway and operator to the agent's HTTP API
  (with client certificates, on top of the agent token), the agent to the
  gateway's remote API, and the shim to the agent (around the shim-token
  handshake). SFTP between the gateway and the agent is SSH either way.
  Certificates are renewed by the operator and reloaded without restarts.
  `tls.ca.rotation.enabled` (default `false`) also replaces the CA before it
  expires, trusting the new one everywhere before it signs, so nothing
  restarts. `tls.certManager.enabled` (default `false`) has cert-manager issue
  every certificate instead, from `tls.certManager.issuerRef` (a ClusterIssuer)
  or a self-signed CA the chart creates; use an issuer dedicated to
  pelican-k8s, since agents accept any client certificate it signs for the
  names `pelican-gateway` and `pelican-operator`. cert-manager renewing that
  CA with a new key breaks trust until every leaf renews, so give it a long
  lifetime or distribute its bundle separately (trust-manager).
  Turning the value on or off recreates every agent pod and restarts every
  running server: the operator stops it through its game pod and starts it
  again in new pods, and in-flight backups, installs and transfers are lost.
  Switch it at a quiet time. Details, names and rotation: ARCHITECTURE.md
  §12.6.
- With `tls.enabled: false` (the default) that traffic is plain HTTP and plain
  TCP inside the cluster, protected by NetworkPolicy, bearer tokens and the
  mutual shim handshake. NetworkPolicy limits who can connect, not who can
  read: someone who can capture pod traffic can read an agent token, which is
  scoped to one server, the server configuration with its egg variables, and
  console data. Turn TLS on, or use a CNI with transparent encryption, if the
  cluster network is not trusted. A CNI that encrypts between nodes does not
  protect against an observer on the node itself.

## Connection limits

The gateway's and the agent's listeners keep a client without credentials
from holding connections open, as Wings does:

- HTTP (the gateway's Panel API and remote API, the agent's API): 30 s to
  send the request headers, which also bounds the TLS handshake. Until a
  request authenticates (node token, agent token, a signed download, upload
  or transfer token, the agent's own token) it has 30 s to send its body and
  read the response; then the limit is lifted, so uploads, downloads,
  transfers and long Panel calls take as long as they need. A websocket is
  exempt once upgraded. Idle keep-alive connections close after 2 minutes.
  The agent's preStop hook, which kubelet calls without credentials, may take
  up to 16 minutes, as long as it waits for the server to stop.
- SFTP (the gateway's relay): the SSH handshake, login included, has to finish
  within 2 minutes. At most `gateway.sftp.maxPendingConnections` (128)
  connections are in it at once, and at most
  `gateway.sftp.maxPendingConnectionsPerIP` (16) from one client IP, or one
  IPv6 /64; more are closed at once. The SFTP Service keeps client addresses
  (`externalTrafficPolicy: Local`); behind a proxy that hides them, raise the
  per-IP limit. When the process runs out of file descriptors the relay backs
  off instead of retrying at once.

## Shared clusters

On a cluster that also runs other workloads:

- Agent pods run with PriorityClass `pelican-agent` (value 1000,
  `preemptionPolicy: PreemptLowerPriority`). An agent that follows its game
  pod to a full node evicts lower-priority pods there when that makes room for
  it, which includes other workloads' pods at the default priority 0. Set
  `agentPriorityClass.preemptionPolicy: Never` to stop that; the agent pod
  then stays `Pending` until the node has room, and the server does not start
  meanwhile (GameServer phase `Pending`, `AgentReady=False`).
  Kubernetes does not let a PriorityClass's `preemptionPolicy` change, so on
  an installed release delete the PriorityClass `pelican-agent` right before
  the `helm upgrade` that changes it. A pod takes the policy when it is
  created, so running agent pods keep the old one until they are replaced.
- With `tls.certManager.enabled`, cert-manager lets a Certificate in any
  namespace use a ClusterIssuer, the chart-created one included. Anyone who
  may create Certificates in some namespace can therefore get a client
  certificate for `pelican-gateway` that agents accept (they still require the
  agent token). Limit what the issuer signs with cert-manager's
  approver-policy, or keep Certificate creation to cluster administrators. A
  namespace selector alone is not enough, because the operator creates
  Certificates in the servers namespace: approve `pelican-gateway` and
  `pelican-operator` (client auth) only from the release namespace, and from
  the servers namespace only the agents' `gs-<uuid>-agent` server certificates
  (`digital signature`, `server auth`, no `client auth`). approver-policy only
  restricts anything once cert-manager's own approver is off
  (`disableAutoApproval: true` in cert-manager's chart from v1.15, the
  version's own setting before that); otherwise it approves every request for
  a cert-manager issuer (`Issuer` or `ClusterIssuer`). A
  compromised operator could request certificates from any ClusterIssuer;
  policies on those issuers cover that.

## Blast radius

A compromised game process can read and write its own files and use the game
pod's allowed egress: the internet, the shim port of its own agent, and what
the class allows inside the cluster. With `inClusterEgress.gameServers` (on by
default) that includes every port of other servers' game pods, and
`inClusterEgress.additional` adds the configured destinations; turn the first
off when servers must not reach each other. Every connection to the shim port
must answer a challenge keyed
with the shim token. Only the shim carries the token in its environment, and it
makes itself non-dumpable before it reads the token and before it starts the
game (until then it is the only process in the game container's PID namespace); the readiness probe connects to the shim instead of executing anything in
the container, and the shim removes the token from the game's environment. The game process cannot read the token and cannot pose as
the shim: process state, stats and exit codes come
from the shim. It cannot reach the gateway, the operator, its agent's Wings API
or SFTP server, other servers' agents, the Panel, the Kubernetes API, the agent
token or
the node token, and the agent's part of the volume (activity, logs, install
state) is not mounted in its pod.

A compromised agent holds its own Wings token and the shim token: it controls
its own game process and can act as its own server
towards the Panel through the gateway's allow-list (state, activity, install
result, its pending backups) and mint browser tokens for its own server. It
cannot reach other servers' agents, the Panel directly, the Kubernetes API or
the node token.
