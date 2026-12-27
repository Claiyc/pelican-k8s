<h1 align="center">pelican-k8s</h1>

<p align="center">
  <a href="https://github.com/Claiyc/pelican-k8s/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/Claiyc/pelican-k8s/actions/workflows/ci.yaml/badge.svg"></a>
  <a href="https://codecov.io/gh/Claiyc/pelican-k8s"><img alt="Coverage" src="https://codecov.io/gh/Claiyc/pelican-k8s/graph/badge.svg"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=Claiyc_pelican-k8s"><img alt="Quality Gate" src="https://sonarcloud.io/api/project_badges/measure?project=Claiyc_pelican-k8s&metric=alert_status"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=Claiyc_pelican-k8s"><img alt="Maintainability" src="https://sonarcloud.io/api/project_badges/measure?project=Claiyc_pelican-k8s&metric=sqale_rating"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=Claiyc_pelican-k8s"><img alt="Security Rating" src="https://sonarcloud.io/api/project_badges/measure?project=Claiyc_pelican-k8s&metric=security_rating"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/Claiyc/pelican-k8s"><img alt="OpenSSF Scorecard" src="https://api.scorecard.dev/projects/github.com/Claiyc/pelican-k8s/badge"></a>
  <br>
  <a href="https://github.com/Claiyc/pelican-k8s/releases"><img alt="Release" src="https://img.shields.io/github/v/release/Claiyc/pelican-k8s?include_prereleases&sort=semver"></a>
  <a href="https://github.com/Claiyc/pelican-k8s/commits/master"><img alt="Commits since release" src="https://img.shields.io/github/commits-since/Claiyc/pelican-k8s/latest/master?include_prereleases&sort=semver"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/Claiyc/pelican-k8s"></a>
</p>

**A Kubernetes-native backend for [Pelican Panel](https://pelican.dev).**

pelican-k8s presents a whole cluster to the Panel as a single Wings node.
Each game server becomes a `GameServer` custom resource, which an operator
reconciles into ordinary pods: a small agent pod with Wings embedded as a
library, and a game pod that exists only while the server is on. The Panel,
the eggs and the Wings core logic stay unmodified.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/architecture-dark.svg">
    <img alt="Architecture: the Panel calls the gateway over the Wings API; the gateway writes spec and status to the GameServer resource and proxies console, files and SFTP to the agent pod; the operator watches the GameServer and reconciles the agent pod and a game pod per run; the agent drives the shim over the shim protocol, and the shim runs the egg entrypoint. Both pods share the server PVC." src="docs/images/architecture-light.svg" width="860">
  </picture>
</p>

| Component | What it does |
|---|---|
| **gateway** | Looks like one Wings node to the Panel. Turns Panel calls into `GameServer` changes and proxies console, files and SFTP to the right pod |
| **operator** | Reconciles each `GameServer` into an agent pod, a game pod per run, PVC, Services, NetworkPolicies and install Jobs |
| **agent** | [Wings](https://github.com/pelican/wings) as a Go library, one pod per server: files, SFTP, console and backups whether the game runs or not |
| **shim** | Entrypoint of the game pod: PTY, signals, exit codes, stats and the console buffer |

[ARCHITECTURE.md](ARCHITECTURE.md) describes how the system works.

## Panel plugin

An optional [Panel plugin](docs/panel.md#9-the-pelican-k8s-plugin-optional)
shows cluster state in the Panel: why a server does not start, the conditions
of its `GameServer`, setup problems, and a 3D topology of the Kubernetes nodes
with the game and agent pods on them. It is display only.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/panel-topology-dark.webp">
    <img alt="The Topology tab of a node in the Panel, with sample data: 12 Kubernetes nodes with 180 servers. Each game pod is a block as high as its memory request, colored by state, with a small cylinder for its agent pod." src="docs/images/panel-topology-light.webp" width="860">
  </picture>
</p>

## Quick start

You need Kubernetes ≥ 1.33, Helm 3, a StorageClass with volume expansion and
a way to expose the gateway: an Ingress or Route for its API, a `NodePort` or
`LoadBalancer` for SFTP. Game ports use `LoadBalancer` Services here;
`NodePort` and `HostPort` work without a load balancer.
[docs/install.md](docs/install.md) is the full guide with every option.

**1. Deploy the Panel.** Skip this if you already run one
([docs/panel.md](docs/panel.md) has the details).

```bash
helm install pelican-panel oci://ghcr.io/claiyc/pelican-k8s/charts/pelican-panel --version 0.1.10 \
  -n pelican --create-namespace \
  --set panel.url=https://panel.example.com \
  --set ingress.enabled=true --set 'ingress.hosts[0].host=panel.example.com'
kubectl -n pelican exec deploy/pelican-panel -- php artisan p:user:make --admin=1 \
  --email=you@example.com --username=admin --password='<password>'
```

**2. Create the node in the Panel** under Admin → Nodes → Create, then copy
`token_id` and `token` from its *Configuration* tab.

| Field | Value |
|---|---|
| FQDN | `wings.example.com` |
| Communicate over SSL, behind proxy | yes |
| Daemon port, daemon connect port | `8080`, `443` |
| SFTP port | `30022`, or your LoadBalancer port |

**3. Install pelican-k8s.**

```bash
helm install pelican-k8s oci://ghcr.io/claiyc/pelican-k8s/charts/pelican-k8s --version 3.0.0 \
  -n pelican-system --create-namespace \
  --set gateway.panelURL=https://panel.example.com \
  --set gateway.nodeTokenID=<token_id> --set gateway.nodeToken=<token> \
  --set gateway.ingress.enabled=true --set gateway.ingress.host=wings.example.com \
  --set defaultClass.spec.storage.storageClassName=<expandable storage class> \
  --set defaultClass.spec.exposure.mode=LoadBalancer
```

**4. Add allocations to the node and create a server in the Panel** as you
would with Wings, and watch it come up.

```bash
kubectl -n pelican-servers get gameservers
kubectl -n pelican-servers describe gameserver gs-<uuid>   # conditions and events
```

## Documentation

| Document | Contents |
|---|---|
| [docs/install.md](docs/install.md) | Installation, Panel node setup, exposure modes, ingress requirements, OpenShift |
| [docs/panel.md](docs/panel.md) | Deploying the Panel with the `pelican-panel` chart |
| [docs/classes.md](docs/classes.md) | `GameServerClass` reference: storage, exposure, networking, resources, security, installs |
| [docs/operations.md](docs/operations.md) | Day-2: inspecting servers, upgrades, backups and snapshots, troubleshooting |
| [docs/compatibility.md](docs/compatibility.md) | Wings feature parity and tested platforms |
| [docs/security.md](docs/security.md) | Trust boundaries, tokens, pod security, network policies |
| [docs/development.md](docs/development.md) | Building, testing, the code map, Wings and its hooks, release process |
| [ARCHITECTURE.md](ARCHITECTURE.md) | How the system works: components, resources, flows, security |
| [docs/wings-panel-contract.md](docs/wings-panel-contract.md) | Wings ⇄ Panel protocol reference |

## How it relates to Wings

The agent imports [Wings](https://github.com/pelican/wings) as a Go module and
plugs into it through a few opt-in hooks, all of them in upstream Wings. CI
checks compatibility with the pinned Wings on every run and with upstream
`main` every night. [docs/development.md](docs/development.md#wings-as-a-dependency) has
the details.

## Contributing

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md).
Security issues: see [SECURITY.md](SECURITY.md).

## License

[Apache License 2.0](LICENSE). Wings (MIT) is a dependency (see
[NOTICE](NOTICE)); the Panel (AGPL-3.0) is used unmodified as a separate service.
