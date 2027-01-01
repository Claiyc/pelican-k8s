# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/) and the project uses
[Semantic Versioning](https://semver.org/) once tagged.

## [Unreleased]

## [3.0.1] - 2027-01-01

### What's Changed
* docs: use technical language for the Panel plugin by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/257
* ci: enable auto-merge for Dependabot pull requests by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/260
* build(deps): bump softprops/action-gh-release from 3.1.0 to 3.1.1 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/259
* docs: link the README to the Panel plugin on the Pelican Hub by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/261
* build(deps): bump github.com/creack/pty from 1.1.24 to 1.1.25 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/262

## [3.0.0] - 2026-12-27

### Added
* Optional, read-only Panel plugin, attached to each release (docs/panel.md, section 9). For users: a status banner on the console page with the cause of a failed start or an unreachable address, and a warning on the Backups page for non-persistent local backups. For administrators: a list of servers with active problems, a Kubernetes tab on servers (scheduling, resources, pending changes, conditions) and on nodes (configuration checks, orphaned `GameServer` resources).
* Topology tab of the plugin on the node page: interactive 3D view of Kubernetes nodes, game pods and agent pods, refreshed every 10 seconds, based on the new gateway endpoint `GET /api/pelican-k8s/v1/topology`.
* Gateway endpoints for the plugin: `GET /api/pelican-k8s/v1/info`, `/servers` and `/servers/{uuid}`. The chart value `gateway.nodePortRange` declares a non-default `--service-node-port-range`.

### Changed
* A game server image that cannot be pulled shows as `GamePodReady=False` with reason `ImagePullFailed` and as a console line, both with the image and the registry's answer. It used to read `Starting`.

### Fixed
* The `pelican-panel` chart keeps installed Panel plugins on its volume (chart `0.1.10`). They were gone after every restart of the Panel pod; install them once more after the upgrade.
* The gateway sends the CORS headers Wings sends and answers preflight requests. Without them the Panel showed "Node is not reachable from your browser" on a working node, and the browser refused file uploads to it.
* A server created without running its egg's install script (*Run Install Script?* off) finishes installing. It stayed in the phase `Installing`, and with a shared LoadBalancer address it never started.
* The first server to start on a shared LoadBalancer address starts while its agent has work in progress, such as a backup or an SFTP session. Its game pod stayed `Pending` until the work ended.

### What's Changed
* panel-plugin: show setup problems and warn about local backups by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/242
* operator: report an image that cannot be pulled as ImagePullFailed by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/244
* panel-plugin: show where servers and agents run in a 3D view by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/245
* panel-plugin: show what is wrong with a server by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/246
* build(deps): bump codecov/codecov-action from 7.1.1 to 7.2.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/247
* Plan an optional Panel plugin, remove the v2 plan by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/184
* ci: import the contract suite's egg from the repository by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/249
* charts/pelican-panel: keep the Panel's plugins on the volume by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/250
* panel-plugin: use Kubernetes terms for headings and labels by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/251
* gateway: send Wings' CORS headers and answer preflight requests by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/252
* operator: finish installs whose script is skipped by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/253
* docs: mention the Panel plugin in the README by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/255
* operator: schedule the first server on a shared address while its agent is busy by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/254
* panel-plugin: put releases on a branch for the Pelican Hub by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/256

## [2.8.0] - 2026-12-25

### Upgrade notes
* Pelican Panel `v1.0.1` downloads eggs from a URL and delivers webhooks only when the host resolves to public addresses. If yours are inside the cluster or on the local network, list the hosts in `APP_EGG_ALLOWED_HOSTS` and `APP_WEBHOOK_ALLOWED_HOSTS` through the `pelican-panel` chart's `panel.extraEnv` (docs/panel.md).

### Changed
* The `pelican-panel` chart deploys Pelican Panel `v1.0.1` (chart `0.1.9`); docs/wings-panel-contract.md is re-verified against it.

### What's Changed
* build(deps): bump softprops/action-gh-release from 3.0.6 to 3.1.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/237
* build(deps): bump golangci/golangci-lint-action from 9.3.0 to 10.0.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/236
* Bump the Panel chart to v1.0.1 and re-verify the contract by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/240

## [2.7.5] - 2026-12-21

### What's Changed
* build(deps): bump SonarSource/sonarqube-scan-action from 8.5.1 to 9.0.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/234
* build(deps): bump the kubernetes group with 4 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/233

## [2.7.4] - 2026-12-18

### What's Changed
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/228
* Allow scheduling slack in TestAuthenticationEndsWithTheHandshake by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/231
* build(deps): bump golang.org/x/crypto from 0.61.0 to 0.62.0 in the golang-x group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/232

## [2.7.3] - 2026-12-17

### Fixed
* The game process gets `TERM=xterm` unless the image or the egg sets `TERM`, as a Docker container with a TTY does under Wings. Start scripts that look for a terminal, such as itzg/minecraft-server's, printed `tput: No value for $TERM and no -T specified` to the console on every start. Egg install scripts get the same default, as in Wings' installer container.

### What's Changed
* build(deps): bump softprops/action-gh-release from 3.0.5 to 3.0.6 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/224
* Give egg install scripts TERM=xterm too by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/227

## [2.7.2] - 2026-12-16

### Security
- A client without credentials could hold connections to the gateway's Panel API and remote API, and to the agent, open indefinitely by sending a request body slowly or never reading the response, and so exhaust the process's file descriptors. A request now has 30 s to send its body and read the response until it authenticates, as in Wings (GHSA-35pp-hxhw-x895); authenticated uploads, downloads, transfers, long Panel calls and websockets are not limited. Idle keep-alive connections close after 2 minutes on every listener; the Panel API kept them for 2 hours, and the remote API and the agent indefinitely.
- A client without credentials could exhaust the gateway's file descriptors through the SFTP port, taking down SFTP, the Panel API, consoles and agent calls on the node: the relay put no deadline on the SSH handshake and no limit on connections in it. The handshake, login included, now has 2 minutes, at most 128 connections may be in it at once and at most 16 from one client IP (`gateway.sftp.maxPendingConnections`, `gateway.sftp.maxPendingConnectionsPerIP`), as in Wings (GHSA-959f-x3mf-g956). A failing accept, as when the process is out of file descriptors, backs off instead of pinning a CPU core.

### Added
* Class `imageResolution.serverDirMounts` mounts the server directory at extra paths in the game container, for images matching a glob that keep their files outside `/home/container`, such as `itzg/minecraft-server` with `/data`. Their files now land in the server directory instead of an anonymous volume that the file manager, SFTP and backups never saw and that disappeared with the game pod.

### What's Changed
* Mount the server directory at extra paths for images like itzg/minecraft-server by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/221
* Bound unauthenticated HTTP and SFTP connections to the gateway and agent by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/223

## [2.7.1] - 2026-12-14

### What's Changed
* Clear the SonarQube issues that dropped Security to B by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/214
* build(deps): bump the kubernetes group with 4 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/217
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/216
* build(deps): bump golang.org/x/crypto from 0.60.0 to 0.61.0 in the golang-x group across 1 directory by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/218

## [2.7.0] - 2026-12-12

### Changed
* pelican-k8s is built on Pelican Wings `v1.0.0`, and the `pelican-panel` chart deploys Pelican Panel `v1.0.0` (chart `0.1.8`); docs/wings-panel-contract.md is re-verified against both. Wings `v1.0.0` refuses renames that would move a denylisted file in or out of a protected path, and SFTP directory deletes keep denylisted files, as the HTTP API already did.

### Fixed
* Wings `v1.0.0` refuses a token whose `nbf` is ahead of its clock. The gateway dated the `nbf` of the backup-download tokens it issues itself (restores from another server's local backup) at the second it signed them, so an agent on a node whose clock was behind the gateway's could refuse them; they now carry an `nbf` five minutes back, as the Panel's tokens do. The gateway also checks `nbf` itself, so a not yet valid token is refused before an incoming transfer creates a server for it.

### Changed
* The `pelican-panel` chart deploys Pelican Panel `v1.0.0-rc.5` (chart `0.1.7`); docs/wings-panel-contract.md is re-verified against it.

### Fixed
* The gateway's `GET /api/servers` polls the agents at most 16 at a time and answers within 3 s, taking the state of servers whose agent has not answered from their GameServers. Panel `v1.0.0-rc.5` renders its server lists from this call with a 5 s limit and marks the whole node unreachable when it is late, which polling one agent after another could cause with a few slow agents.

### What's Changed
* build(deps): bump golang.org/x/crypto from 0.59.0 to 0.60.0 in the golang-x group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/206
* Bump the Panel chart to v1.0.0-rc.5, bound GET /api/servers agent polls by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/209
* build(deps): bump golang.org/x/sys from 0.50.0 to 0.51.0 in the golang-x group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/208
* Bump Wings and the Panel chart to v1.0.0 and re-verify the contract by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/212
* build: Go 1.27.5 and golang.org/x/net v0.64.0 for new advisories by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/213

## [2.6.0] - 2026-12-08

### What's Changed
* Run game servers under a sandboxed runtime (gVisor) by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/202

## [2.6.0-beta1] - 2026-12-07

### Upgrade notes
* Game pods are recreated once each server's process is offline: the readiness probe and the shim's flags change. A GameServerClass managed outside the chart must use this release's shim image (`spec.images.shim`), since an older shim refuses the new `--ready-addr` flag.
* `kubectl exec` into game pods is denied by default (`admissionPolicies.denyGameExec`); use `kubectl debug --target=game` (docs/operations.md).

### Added
* `runtimeClassName` on `GameServerClass` (chart `defaultClass.spec.runtimeClassName`), applied to game pods, agent pods and install Jobs, for a sandboxed runtime such as gVisor.
* `agentRuntimeClassName` on `GameServerClass` puts agent pods on another RuntimeClass, or the node's default runtime, than `runtimeClassName`.
* The GameServer condition `RuntimeClassReady` and the event `RuntimeClassNotFound` report a RuntimeClass the class names that does not exist.
* The admission policy `pelican-game-no-exec` (`admissionPolicies.denyGameExec`, on by default) denies `kubectl exec` into game pods, whose processes would carry the shim token where the game process can read it. Use `kubectl debug --target=game` instead (docs/operations.md).

### Fixed
* Under gVisor, whose containers have no cgroup hierarchy, the shim takes memory, CPU and disk usage from the container's processes in `/proc` instead of reporting nothing, so the Panel shows real figures.
* An in-place resize the kubelet fails to apply now gives the server a new game pod once its process is offline, instead of waiting for an unrelated recreate (`ResizePending` reason `ResizeError`).
* Game pods start under gVisor: the shim is copied readable (mode 0555) and the game container's readiness probe dials the shim on port 8083 (or the next port no allocation uses) instead of executing `shim ready`, so no process but the non-dumpable shim carries the shim token. The game pod template changes, so every server gets a new game pod once its process is offline after the upgrade.

### What's Changed
* Run game servers under a sandboxed runtime (gVisor) by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/202

## [2.5.0] - 2026-12-05

### What's Changed
* build(deps): bump the kubernetes group with 4 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/193
* build(deps): bump softprops/action-gh-release from 3.0.4 to 3.0.5 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/196
* Bump Wings to v1.0.0-rc.4 and re-verify the contract by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/197
* ci: trigger the release PR's label refresh with pull_request by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/198

## [2.4.2] - 2026-11-27

### What's Changed
* ci: pin the Scorecard action back to v2.5.0 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/188
* build(deps): bump SonarSource/sonarqube-scan-action from 8.5.0 to 8.5.1 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/190
* build(deps): bump github.com/pkg/sftp from 1.13.12 to 1.13.13 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/191
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/192

## [2.4.1] - 2026-11-23

### What's Changed
* Require upstream Wings and drop the Claiyc/wings fork by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/183
* build(deps): bump ossf/scorecard-action from 2.5.0 to 2.6.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/187
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/186

## [2.4.0] - 2026-11-20

### What's Changed
* build(deps): bump sigs.k8s.io/controller-runtime from 0.25.2 to 0.25.3 in the kubernetes group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/176
* build(deps): bump actions/setup-go from 7.0.0 to 7.1.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/181
* Bump to Wings v1.0.0-rc.3 and Panel v1.0.0-rc.4, support creating a server from a backup by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/180
* ci: make Placement, CodeQL, Trivy, Codecov and SonarCloud required checks by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/182

## [2.3.1] - 2026-11-16

### What's Changed
* build(deps): bump SonarSource/sonarqube-scan-action from 8.4.1 to 8.5.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/174
* build(deps): bump golang.org/x/crypto from 0.58.0 to 0.59.0 in the golang-x group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/173

## [2.3.0] - 2026-11-16

### What's Changed
* build(deps): bump azure/setup-helm from 5.0.1 to 5.1.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/162
* build(deps): bump go.opentelemetry.io/otel/trace from 1.44.0 to 1.47.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/163
* docs: replace ASCII architecture sketch in README with an SVG diagram by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/166
* charts/pelican-panel: deploy Pelican Panel v1.0.0-rc.3 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/167
* Bump Wings to v1.0.0-rc.2 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/168
* Pin Wings to pelican-k8s-hooks 67d4ae1 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/169
* Pin Wings to pelican-k8s-hooks 8d2dbe9 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/170
* hack/gen-architecture-diagram.py: fix the path-traversal finding, make output reproducible by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/171
* ci: fail the quality reports job with the SonarQube Cloud quality gate by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/172

## [2.2.4] - 2026-11-12

### What's Changed
* build(deps): bump golang.org/x/sys from 0.49.0 to 0.50.0 in the golang-x group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/159
* build(deps): bump docker/login-action from 4.7.0 to 4.8.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/158
* build(deps): bump softprops/action-gh-release from 3.0.3 to 3.0.4 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/157
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/156
* build: Go 1.27.4 for GO-2026-6859 (net/http) by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/161

## [2.2.3] - 2026-11-06

### What's Changed
* build(deps): bump brotli and klauspost/compress for govulncheck by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/153
* build(deps): bump helm/kind-action from 1.15.1 to 1.15.2 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/151
* build(deps): bump SonarSource/sonarqube-scan-action from 8.4.0 to 8.4.1 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/152
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/150
* gateway/sftprelay: stop the no-agent tests hanging on a dropped connection by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/155

## [2.2.2] - 2026-11-02

### What's Changed
* build(deps): bump the kubernetes group with 4 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/144
* build(deps): bump SonarSource/sonarqube-scan-action from 8.3.0 to 8.4.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/145
* chore: run Dependabot daily instead of weekly by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/147
* build(deps): bump golang.org/x/net from 0.60.0 to 0.62.0 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/148

## [2.2.1] - 2026-10-26

### What's Changed
* build(deps): bump docker/login-action from 4.6.0 to 4.7.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/141
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/140
* build(deps): bump github.com/pkg/sftp from 1.13.11 to 1.13.12 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/139
* agent: write exit-code atomically in the installer tests by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/143

## [2.2.0] - 2026-10-22

### What's Changed
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/135
* charts/pelican-panel: deploy Pelican Panel v1.0.0-rc.2 by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/137
* ci: decide minor and major releases only by labels on the release PR by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/138

## [2.1.0] - 2026-10-14

### What's Changed
* build(deps): bump actions/upload-artifact from 7.0.1 to 7.0.2 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/133
* build(deps): bump helm/kind-action from 1.15.0 to 1.15.1 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/132
* build(deps): bump actions/download-artifact from 8.0.1 to 8.0.2 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/131
* build(deps): bump ossf/scorecard-action from 2.4.4 to 2.5.0 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/130
* build(deps): bump the codeql-action group with 3 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/129
* build(deps): bump github.com/go-logr/logr from 1.4.3 to 1.4.4 by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/128
* build(deps): bump the golang-x group with 2 updates by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/127

## [2.0.0] - 2026-10-11

### What's Changed
* chart: run gateway and operator highly available by default by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/77
* charts: add values.schema.json to both charts by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/79
* ci: cancel superseded PR runs and skip PR image builds by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/84
* ci: release as a pre-release when the release PR is labelled prerelease by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/96
* v2: run every server as an agent pod and a game pod (2.0) by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/85
* ci: keep the docs on the last release during a pre-release and open the release PR after it by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/97
* operator: let servers share a MetalLB address under externalTrafficPolicy Local by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/98
* shim: bound unauthenticated connections to the agent's shim port by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/101
* operator: keep 1.x servers in their power state across the 2.0 upgrade by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/99
* security: let shared clusters stop agent pods from preempting other pods by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/102
* docs: list the HA chart defaults and the values schema in the changelog by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/100
* Accept incoming server transfers from other Wings nodes by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/104
* operator: delete a failed transfer's copy with its volume by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/105
* gateway: ask for the console token after the agent's boot second by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/106
* docs: bring the docs up to date with master by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/109
* gateway: keep a server running across a shared-address move by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/111
* Fix the findings of the 2.0.0-beta1 live test by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/110
* Fix the findings of the 2.0.0-beta2 live test by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/113
* ci: keep the release PR when prerelease asks for a beta with nothing new by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/114
* operator: one exposure Service per protocol on a shared LoadBalancer address by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/117
* operator: delete the game pod with a kill by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/116
* agent: end a superseded install, so a Reinstall during an install works by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/118
* chart: extraClasses — more GameServerClasses from the default class by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/121
* shim: offer a newer connection only once the replaced one has ended by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/119
* shim, operator: report a terminated install Job as failed by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/122
* docs: a class switch that changes only resources resizes the running pod in place by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/123
* docs: qualify which class changes resize a running pod in place by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/124
* security: fix the open code scanning findings and harden the Panel client by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/126

### New Contributors
* @jadrian2006 made their first contribution in https://github.com/Claiyc/pelican-k8s/pull/104

## [2.0.0-beta4] - 2026-10-11

### Added
- Chart value `extraClasses`: more GameServerClasses, keyed by name, each `defaultClass.spec` deep-merged with the entry. The chart sets `images`, `agentConfigMap`, the ServiceAccounts and `agentPriorityClassName` on them as on the default class, so they follow every upgrade; a class created by hand has to have its `images` copied after each one. Example: `burst: {resources: {memoryRequestPercentOfLimit: 30}}`, a class for mostly idle servers that reserves 30% of each server's memory limit.

### Fixed
- On OVN-Kubernetes (OpenShift) a server on a LoadBalancer address answered no TCP connection under `externalTrafficPolicy: Local`: OVN-Kubernetes forwards only one protocol of a port that one Service carries as TCP and UDP, the one listed last, which was UDP. Where a sharing annotation is set (`loadBalancer.provider: metallb` or `sharingAnnotation`), the operator now writes one Service per protocol on the same address, `gs-<uuid>` for TCP and `gs-<uuid>-udp` for UDP.
- A kill sent while a restart was waiting for the process to stop did not stop the server: it stayed at `stopping` until a second kill or the end of the game pod's grace period (11 minutes by default). Wings lets the kill pass and the waiting restart then starts the process again; that start landed in a game pod the operator was already removing, whose shim stopped it with the egg's stop command, which a server that is still starting may ignore. A kill now deletes the game pod with a grace period of one second.
- A Reinstall while an install was still in flight, for example one whose Job waited for room on the agent's node, left the server unable to install until its agent pod was deleted. The operator superseded the older generation and the gateway answered its poll with `Superseded`, but the agent's installer waited only for an exit code or `Failed`, so it kept Wings' install lock for good: the new install failed at once with `install: cannot obtain installation lock`, the Panel showed `reinstall_failed`, every further Reinstall failed the same way, and the agent reported `install` as in-flight work, so it was never moved or recreated. The installer now ends a superseded run within one poll, also when the deleted Job's killed script still left an exit code (which counted as a finished, by default successful, install), and drops its result, which would have been recorded against the newer generation. The agent answers the newer generation's `/install` or `/reinstall` with `409` and `X-Pelican-K8s-Install-Locked: true` until the lock is free and the dropped report has gone, which the operator retries. A run that took the lock before the newer generation but prepared after it, which the gateway hands the newer generation, is adopted by the operator (`InstallAdopted`) instead of being asked for again; a power action's `409` is not. An agent that is already stuck this way needs its pod deleted once: an upgrade does not replace it while it reports in-flight work.
- An install Job that timed out, was deleted or was evicted was reported as a finished install, by default a successful one: the shim wrote the killed script's exit code (143), and the installer took it as the result. Recent Kubernetes versions mark such a Job failed only after its pod has ended, so asking the gateway first did not help. The shim now writes no exit code when its pod is terminated and exits non-zero, so the Job fails and the installer reports the failure (or drops the result of a superseded generation). An exit code is also the result only once the gateway confirms that the generation is current and its Job did not fail, and the installer keeps waiting while the gateway does not answer.
- A Reinstall deleted the previous generation's install Job even when it had already finished, so a failed Job's logs did not stay for their hour. Only an in-flight Job is deleted now.
- A shim connection that a newer one replaced could still be handed to the agent once, in the moment between its close and its read loop ending; the agent's first call on it then failed. The listener now marks a connection as replaced before it closes it, and never hands out a marked one. This also made `TestAcceptSkipsDeadConnections` fail now and then.

### What's Changed
* operator: one exposure Service per protocol on a shared LoadBalancer address by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/117
* operator: delete the game pod with a kill by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/116
* agent: end a superseded install, so a Reinstall during an install works by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/118
* chart: extraClasses — more GameServerClasses from the default class by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/121
* shim: offer a newer connection only once the replaced one has ended by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/119
* shim, operator: report a terminated install Job as failed by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/122
* docs: a class switch that changes only resources resizes the running pod in place by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/123

## [2.0.0-beta3] - 2026-10-11

### Changed
- An install Job no longer reserves a share of the server it installs. Its CPU request is the class's `resources.minCpu` (100m) instead of the game container's request, a quarter of the server's CPU limit by default, and its memory request is at most the class's `install.resources.memory` where the class sets it (the chart's default class: 1Gi); without that value it stays the game container's request. The limits stay `max(server, class)`. An install for a server with a large limit waited for that much free CPU on the node.
- Lower default requests, from what the components use: gateway and operator 10m CPU and 64Mi memory each (50m and 128Mi before), and the agent pod of every server 10m and 64Mi (class `resources.agent`, 50m and 128Mi before). The memory limits stay at 512Mi. Agent pods are recreated with the new template once their server is offline.

### Fixed
- With `tls.enabled: false`, every server that still had a certificate Secret from an earlier `tls.enabled: true` went to `Error` and was no longer driven: a server that should run stayed off. 2.0.0-beta2 deletes those Secrets, and the operator's Role allowed that only with cert-manager. The Role now allows it, and a Secret that cannot be deleted no longer fails the reconcile.
- The operator and MetalLB rewrote every LoadBalancer Service about twenty times a second for as long as it existed. The operator replaced the Service's annotations with its own and so removed MetalLB's `metallb.io/ip-allocated-from-pool`; MetalLB set it again, and that write triggered the next reconcile. The operator now leaves annotations it did not set, records its own keys in `pelican-k8s.io/managed-annotations`, and does not write a Service that already matches. This is also what made a failing reconcile repeat several times a second.
- A start printed "Pulling the image and starting the game container..." before the line about the volume, and again after it.

### What's Changed
* Fix the findings of the 2.0.0-beta2 live test by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/113
* ci: keep the release PR when prerelease asks for a beta with nothing new by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/114

## [2.0.0-beta2] - 2026-10-11

### Added
- Servers can share one LoadBalancer address under `externalTrafficPolicy: Local` (class `exposure.loadBalancer.sharingAnnotation`, e.g. MetalLB's `metallb.io/allow-shared-ip`). Their Services select the game pods by a shared-address label and target server-specific named ports, and their game pods run on one node, where the load balancer announces the address. A running server found on another node is stopped and its game pod recreated there (`RecreatePending`, reasons `SharedIPNodeMismatch` and `SharedIPPortsOutdated`).
- A start prints what it waits for on the console while the game pod is not up: the pod being created, a node that fits it, the volume, the image. The Panel shows `offline` until the process starts, and the console used to stay empty for that time.

### Changed
- Switching `tls.enabled` restarts every running server instead of waiting for it to be offline: the operator stops it through its game pod and starts it again in new pods (`RecreatePending`, reason `TransportChanged`).

### Fixed
- Switching `tls.enabled` on an installation with servers left every server in `Error`, with the file manager and the console unreachable, until its agent pod was deleted by hand. The operator and the gateway spoke the new setting to agent pods still on the old one, and the operator waited for an answer from them before replacing them. It now replaces the pods of the old setting without asking.
- A reconcile that kept failing ran several times a second: it stamped `AgentReady` anew each time, and that status write triggered the next one. Conditions keep their transition time while their status does not change, so a failing reconcile backs off.
- `status.process` could stay `running`, and the phase `Running`, for a server without a game pod, when its agent pod was replaced while the process went. The operator records `offline` for a server without a game pod.
- With `tls.enabled: false` the certificate Secrets `gs-<uuid>-tls` of an earlier `tls.enabled: true` stayed. The operator deletes them once no pod mounts them.
- The gateway printed a controller-runtime stack trace (`log.SetLogger(...) was never called`) half a minute after it started.

### What's Changed
* docs: bring the docs up to date with master by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/109
* gateway: keep a server running across a shared-address move by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/111
* Fix the findings of the 2.0.0-beta1 live test by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/110

## [2.0.0-beta1] - 2026-10-11

### Added
- Incoming server transfers: the Panel's Transfer action moves a server from a Docker Wings node to the cluster. The gateway creates the server without an install, its agent receives the files, and the result is reported to the Panel; a failed transfer removes the copy and its volume, whatever the class `deletionPolicy`. Transfers away from the cluster still answer `501`.

### Changed
- BREAKING: every server runs in two pods. The agent pod `gs-<uuid>-agent-0` (StatefulSet `gs-<uuid>-agent`) serves files, SFTP, the console and backups for as long as the server exists. The game pod `gs-<uuid>-0` (StatefulSet `gs-<uuid>`) runs only while the server is on, so a stopped server requests no game resources. `kubectl logs gs-<uuid>-0 -c agent` becomes `kubectl logs gs-<uuid>-agent-0`; `kubectl logs gs-<uuid>-0` still shows the console.
- BREAKING: the shim reaches the agent over TCP, on port 8082 of the headless Service `gs-<uuid>-agent`, and stops the process with the egg's stop configuration on SIGTERM. Each pod has its own NetworkPolicy: `gs-<uuid>` for the game pod and `gs-<uuid>-agent` for the agent pod.
- The scheduler places the game pod and the agent follows it. The game pod prefers the agent's node (class `scheduling.preferAgentNode`, default `true`) and requires it while the agent has in-flight work. An agent pod on another node is moved to the game pod's node once it is idle (`AgentRelocating`). Archives of the local backup adapter live on the agent pod's scratch volume and are lost when it moves.
- Agent pods run under their own ServiceAccount `pelican-agent` (class `agentServiceAccountName`) and PriorityClass `pelican-agent` (class `agentPriorityClassName`, chart `agentPriorityClass`), which ranks above game pods.
- A process that exits without Wings restarting it leaves the server stopped: after a minute offline the gateway sets `desired: Stopped` and the game pod goes, as the Panel shows it.
- The chart runs the gateway and the operator with two replicas each by default (`gateway.replicas`, `operator.replicas`), preferably on different nodes (`podAntiAffinity: soft`) and covered by a PodDisruptionBudget with `maxUnavailable: 1` (`gateway.podDisruptionBudget`, `operator.podDisruptionBudget`). Gateway replicas are active/active; operator replicas elect a leader. On a single-node cluster set `podDisruptionBudget.enabled: false` for both, or a node drain waits for the budget.
- BREAKING: both charts ship a `values.schema.json`, and Helm rejects values that do not match it, including misspelt or unknown keys in the objects the chart models.
- New conditions `GamePodReady` and `AgentRelocating`; `status.game` records the game pod and its node, `status.agent.node` the agent's.

### Fixed
- Upgrading from 1.x keeps each server doing what its process did. 1.x recorded a Panel restart as a stop, so a running server would have stayed off after the upgrade; the operator now sets `desired` from the 1.x process state (`LegacyPowerAdopted`). It also deletes every 1.x StatefulSet, including one whose pod is already gone, deletes the 1.x pod, and waits for that pod to be gone before it writes the new NetworkPolicies or starts the agent pod, so the 1.x shutdown path still works and two agents never share the volume.
- A connection to an agent's shim port that never authenticates can no longer make the agent buffer a 4 MiB line: lines are limited to 4 KiB until the handshake passes, and the agent authenticates at most 16 connections at once.
- A restart from the Panel no longer records the server as stopped. The gateway took the restart's own `stopping` → `offline` for a stop typed into the console and set `desired: Stopped`, so after a node drain or pod recreation the server stayed off.
- A process that reached `running` moments after `starting` could stay at `starting` in `status.process`, because the agent's two state posts arrived in the wrong order. The gateway now records the state the agent reports on a fresh poll, and writes it only if the GameServer did not change since before the poll, so with several gateway replicas an older poll cannot overwrite a newer one. When that poll fails it records the posted state and polls the agent again until it answers.

### Security
- Built with Go 1.27.2 and `golang.org/x/net` v0.60.0, which fix the `net/http`, HTTP/2, `crypto/tls`, `mime/multipart` and `html/template` advisories GO-2026-6599, -6600, -6603, -6604, -6605, -6607, -6608, -6610, -6611, -6612, -6613 and -6617.

### Added
- `agentPriorityClass.preemptionPolicy` (default `PreemptLowerPriority`). `Never` stops agent pods from evicting other pods on a full node, for clusters shared with other workloads; docs/security.md "Shared clusters" also covers the cert-manager ClusterIssuer on such clusters.
- Open consoles survive an agent pod replacement: the gateway holds the browser's websocket for up to `gateway.agentWait` (default `120s`), moves it to the new agent and asks the Panel for a fresh token. File-manager and other HTTP calls wait up to 10 s for the new agent.
- `tls.enabled` (default `false`) encrypts the traffic between the gateway, the operator, the agents and the shims with TLS 1.3 from an internal CA the operator keeps in Secret `<release>-ca` (#76). The gateway and the operator present client certificates to agents in addition to the agent token, the agent's remote API calls verify the gateway, and the shim verifies its agent. The operator issues and renews the certificates (`gs-<uuid>-tls`, `<release>-gateway-tls`); the components reload them without a restart. `tls.ca.rotation.enabled` (default `false`) replaces the internal CA automatically before it expires, without restarts, and `tls.certManager.enabled` (default `false`) issues every certificate through cert-manager instead (a configured issuer or a chart-created self-signed CA). Agents accept only the gateway's and the operator's client certificates.
- The *Placement* workflow (`hack/e2e-placement.sh`, `test/placement`) runs the placement scenarios on a kind cluster with three workers.

### What's Changed
* chart: run gateway and operator highly available by default by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/77
* charts: add values.schema.json to both charts by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/79
* ci: cancel superseded PR runs and skip PR image builds by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/84
* ci: release as a pre-release when the release PR is labelled prerelease by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/96
* v2: run every server as an agent pod and a game pod (2.0) by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/85
* ci: keep the docs on the last release during a pre-release and open the release PR after it by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/97
* operator: let servers share a MetalLB address under externalTrafficPolicy Local by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/98
* shim: bound unauthenticated connections to the agent's shim port by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/101
* operator: keep 1.x servers in their power state across the 2.0 upgrade by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/99
* security: let shared clusters stop agent pods from preempting other pods by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/102
* docs: list the HA chart defaults and the values schema in the changelog by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/100
* Accept incoming server transfers from other Wings nodes by @jadrian2006 in https://github.com/Claiyc/pelican-k8s/pull/104
* operator: delete a failed transfer's copy with its volume by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/105
* gateway: ask for the console token after the agent's boot second by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/106

### New Contributors
* @jadrian2006 made their first contribution in https://github.com/Claiyc/pelican-k8s/pull/104

## [1.1.0] - 2026-10-06

### What's Changed
* ci: apply the Trivy severity filter to the SARIF upload by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/60
* ci: report coverage and code quality by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/59
* ci: open the release PR as a draft by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/63
* readme: shorten the introduction and the quick start by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/61
* security: fix the SonarQube findings that are real by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/64
* sonar: leave the main packages out of the coverage figure by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/68
* sonar: raise the reliability rating by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/67
* gateway: split wsproxy session.run into pumps and handleAuth by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/66
* operator: split reconcilePod into phases by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/65
* gateway: unit-test the Panel API, Remote API, sync, proxies and startup by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/69
* operator, agent, shim: unit-test the controller, clients and Wings glue by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/70
* ci: leave gocognit out of the SonarQube report by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/72
* ci: run nothing on the release PR while it is a draft by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/71
* gateway: stop doubling the jwt: prefix on token errors by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/73
* ci: let a minor or major label on the release PR itself raise the version by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/74

## [1.0.2] - 2026-10-06

### Fixed
- The contract suite (`hack/e2e-kind.sh`) creates its Paper server again (#50). The Paper egg, imported from `pelican-eggs/minecraft` `main`, gained a required `USER_AGENT` variable for the PaperMC downloads API, so the Panel's variable validation rejected the server before it ever reached the gateway, and the nightly run reported it as Panel drift. The suite now imports the egg at a pinned commit (`EGG_URL` still overrides it) and passes `USER_AGENT` (`EGG_USER_AGENT`). A failing `tinker` call now prints the Panel's exception instead of exiting silently.

### What's Changed
* contract: pin the Paper egg and pass its new USER_AGENT variable by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/51
* docs: add a commits-since-latest-release badge to the README by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/52
* ci: release by merging a generated release PR by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/53
* ci: pick the release version from minor/major PR labels by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/55
* build(deps): bump sigs.k8s.io/controller-runtime from 0.25.1 to 0.25.2 in the kubernetes group by @dependabot[bot] in https://github.com/Claiyc/pelican-k8s/pull/56
* deps: bump Wings to upstream 9fb682f (GHSA-8m75-v66f-m43j) by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/57
* Describe the current system in the docs; fix the documented limitations by @Claiyc in https://github.com/Claiyc/pelican-k8s/pull/58

## [1.0.1] - 2026-10-02

Republishes 1.0.0 with a tree that matches its tag. The images and the OCI chart of 1.0.0 were correct; anything installed from a checkout or the `v1.0.0` git tag was not.

### Fixed
- A chart installed from a checkout or a git tag now runs the images of its own release. `v1.0.0` was tagged with `charts/pelican-k8s/Chart.yaml` still at `0.1.1`. The OCI chart is versioned from the tag by the release workflow and was right, but the Argo CD example (`path: charts/pelican-k8s` at the `v1.0.0` tag) and `helm install charts/pelican-k8s` take `image.tag` from the chart's `appVersion`, so they deployed the 0.1.1 images under a 1.0.0 label. The release workflow now verifies before pushing anything that the tag matches the chart's `version` and `appVersion` and that CHANGELOG.md has a section for it, and `test/docs` checks the same invariants, plus the chart versions stated in the chart READMEs and the Panel guide, on every pull request.
- The release notes carry the changelog again. The release workflow takes them from the CHANGELOG section of the tag, and 1.0.0 had none, so its notes read only "See CHANGELOG.md."; the 1.0.0 section below has been written up after the fact.
- The `pelican-panel` chart is `0.1.2`, unchanged in content. The release workflow pushes it on every tag at the version in its `Chart.yaml`, and 1.0.0 pushed `0.1.1` again over the published artifact.
- The install commands in README.md and docs/install.md, and the Argo CD example, pin this release; the `pelican-panel` README stated chart version `0.1.0`; ARCHITECTURE.md still credited Renovate with keeping Wings and the Panel current.

## [1.0.0] - 2026-10-01

### Changed
- A `LoadBalancer` address that never arrives is explained. `ExposureReady` said "waiting for the LoadBalancer address" indefinitely, which is honest during normal provisioning and useless on a cluster with no load balancer implementation at all (kind, bare kubeadm, single-node OpenShift), where nothing will ever assign one. After a two-minute grace period the condition names that likely cause and the ways out: install an implementation such as MetalLB, or move the class to `NodePort` (allocation ports in the NodePort range) or `HostPort`. docs/install.md now asks for the exposure mode before the first server is created, since nearly every game's default port is below the NodePort range, and docs/operations.md lists the condition.

### Fixed
- The operator no longer deletes and recreates the agent Service on every reconcile. The API server stores a Service rendered without a `type` as `ClusterIP`, and `applyService` read that default as a type change, which it handles by deleting the Service. The agent Service now renders its type explicitly, and the comparison applies the default on both sides so any Service rendered without a type is patched in place.
- The CodeQL steps are bumped together. Every step of the CodeQL Action reads the configuration the `init` step wrote and refuses one from another release (`Loaded a configuration file for version '4.38.0', but running version '4.38.1'`), but Dependabot treats `github/codeql-action/init`, `/analyze` and `/upload-sarif` as three dependencies and opens a pull request for each, so a release arrives as up to three changes that each fail on their own and only pass once all of them have landed. `init` and `analyze` are back in step, and a Dependabot group keeps all of the paths in one pull request from now on.
- The nightly contract run no longer files cluster plumbing as Panel drift. The suite asked the Panel for the node's system information about a second after `kubectl rollout status` returned, and a Deployment that has rolled out is not yet an endpoint kube-proxy has programmed, so the Panel's very first call could be refused at the TCP layer. The assertion that the payload carries a `version` then aborted the script without printing anything, the diagnostics showed a healthy gateway and no pods, Services or endpoints, and the workflow opened an `upstream` issue telling the reader to compare the contract document against a Panel version the run had never spoken a word of protocol to. The suite now waits for the gateway to answer `/healthz` from inside the Panel pod - the same DNS and Service path the Panel's own HTTP client takes - before it asks the Panel anything, distinguishes an exception from a missing `version`, dumps the pods, Services and endpoints of both namespaces on failure, and records the step it died in so the nightly issue names it instead of assuming upstream.
- A crash restart that races the game container's own restart no longer fails with `broken pipe`. When the old shim died, its exit event could put the server offline before the agent had noticed the dead connection, so Wings' crash handler called `Start` on it. `Start` retried once on a connection error, but the dead client was not marked done until its reader saw EOF, so the retry could be handed the same connection and fail again. `Start` now closes the dead client and waits for it to be done before it waits for the new shim.

## [0.1.1] - 2026-09-20

### Added
- MetalLB becomes a turnkey `LoadBalancer` option. `exposure.loadBalancer.provider: metallb` supplies the `metallb.io/loadBalancerIPs` and `metallb.io/allow-shared-ip` keys, so a class no longer has to spell them out — a mistyped key is silently ignored by MetalLB and only surfaces as a Service that never gets an address. `gateway.metallb.discoverPools` makes `/api/system/ips` return the addresses of MetalLB's `IPAddressPool` objects, so the Panel's allocation form only offers addresses MetalLB can announce. Explicit `gateway.externalIPs` and the class `exposure.externalIPs` still win, the pools are read with an uncached client because the CRD may be absent, and a missing CRD or missing RBAC falls back to the previous sources. The chart grants `metallb.io/ipaddresspools` reads only when discovery is enabled. Because each Service is pinned to its allocation IP, the address a player sees in the Panel is by construction the address MetalLB announces.
- `resources.memoryRequestPercentOfLimit`, the memory counterpart of `cpuRequestPercentOfLimit`. It defaults to 100, which reserves the Panel's `memory_limit` for every server exactly as before: memory is incompressible, so a server that grows into its limit on a full node is evicted rather than throttled, and reserving the cap is what lets the scheduler prevent that. Lowering it overcommits deliberately. Install Jobs now take their memory request from the game container too, for the same reason they already took their CPU request from it — a Job reserving the full limit would undo the class's overcommit for as long as it runs.
- Contract suite against a real Pelican Panel (`hack/e2e-kind.sh`, workflow `Contract`): a kind cluster runs the Panel from `charts/pelican-panel` and pelican-k8s built from the commit, then drives node registration, server creation and install, power, console websocket, files, SFTP, backup, suspension and deletion through the Panel's own services. It runs on every pull request against the pinned Panel version and nightly against `ghcr.io/pelican/panel:latest`; a nightly failure opens an `upstream` issue.
- Native Go fuzzing of the three parsers on a trust boundary: the shim's JSON-lines protocol, the output ring buffer and the gateway's JWT verification. The seed corpora run with the unit tests; a CI job fuzzes each target for 40s.
- README badges for CodeQL and the OpenSSF Scorecard. The Go Reference badge was dropped: every `pkg.go.dev` page for the module 404s while the badge image is served unconditionally, and 29 of the 37 packages are `internal/`, so there is no reference worth linking.
- `test/supplychain`: guards the pinning and least-privilege invariants above, so a future change cannot quietly reopen the Scorecard findings.
- `test/docs`: the versions in the documented `helm install` commands and the Argo CD example must match the chart versions the tree releases, so a chart bump cannot leave a quick start that fails on its first command.
- `test/supplychain` also asserts that `docker/docker/daemon` and `x/crypto/openpgp` stay out of the build graph; the six outstanding advisories have no fixed version, so not linking them is what keeps them harmless.

### Changed
- The Argo CD example in `docs/install.md` no longer sets `ServerSideApply=true`. On OpenShift an application controller that starts before the `route.openshift.io` API is available keeps a schema without `Route`, and every server-side-applied Application containing a Route then fails to compare until the controller is restarted.
- Pod readiness now carries the game state: the game container is ready only while Wings reports `running` (what the Panel shows as running), so a stopped or starting server shows `1/2` instead of `2/2`. Readiness restarts nothing and gates nothing (no liveness probe on the game container, Services publish not-ready addresses). The pod template changes, so existing pods are marked `RecreatePending` and pick the probe up at their next stop or start.
- Build with Go 1.27. `govulncheck` in CI fails only for reachable vulnerabilities that have a fix.
- Dependency updates come from Dependabot; the Renovate configuration was removed.

### Security
- Every GitHub Action is pinned to a commit SHA and every container base image to a digest, closing the Scorecard *Pinned-Dependencies* finding. Dependabot keeps both current.
- Workflow tokens are scoped to the jobs that need them: `security-events: write` (CodeQL), `contents: write` and `packages: write` (release) and `issues: write` (upstream drift) are no longer granted workflow-wide, closing the Scorecard *Token-Permissions* finding.

### Fixed
- A NodePort the API server refuses is a terminal `PortOutOfRange` condition instead of an endless retry. An allocation port outside `--service-node-port-range` produced a helpful condition and then attempted the Service anyway; the failure overwrote that condition with the raw API error and was returned, so the reconciler retried on a backoff that could never succeed and the explanation never reached the user. The API server stays the authority on the range — the rejection is classified rather than pre-empted, so a widened range still works — and the server is reported as `Error` with no pod, because one no player can reach must not look healthy in the Panel.
- Removing a CPU or memory limit recreates the pod. Setting a server to unlimited in the Panel drops the container limit, which the resize subresource rejects unconditionally, and resources are excluded from the pod template hash because they are normally resizable — so the reconciler retried a permanently doomed resize and the server kept both its old limit and its old request indefinitely. The removal is now detected before the request is made and drives the existing recreate path, which still waits for the process to go offline.
- The shim kills processes that escaped the child's process group. A stop killed the process group, but a process that calls `setsid` leaves it — Wine's `wineserver` does exactly that, so the game it hosts survived every stop, kept its ports bound and held the `WINEPREFIX` lock, and the next start stacked another server against the same prefix until none of them made progress. Everything left in the PID namespace is killed once the supervised process exits, guarded on being PID 1 so the sweep cannot reach beyond a container.
- The shim keeps reaping orphaned processes while no game runs. It forwarded every reaped pid into a channel that is only drained while a process is supervised, so after 16 orphans (for example from `kubectl exec` into a stopped server) the reaper blocked and every later orphan stayed a zombie; a stale entry could also be mistaken for the exit of a later process that reused the pid. Only the supervised process is forwarded now.
- The drift resync takes each server's configuration from the per-server endpoint. The Panel's server list eager-loads the startup variables, which returns the egg default for every variable, so the resync never saw a variable change and could overwrite correct values with defaults.
- A start or restart now syncs the server configuration from the Panel first. The Panel sends no sync for a startup variable change because Wings fetches the live configuration on every boot, but the agent's boot sync is answered from `spec.panel`, so such a change only applied after the next drift resync (up to 15 minutes).
- The image vulnerability scan could not resolve `aquasecurity/trivy-action@0.36.0` (the tags carry a `v` prefix from 0.29 on), so no Trivy results reached code scanning.
- The nightly *Upstream drift* workflow was failing on both jobs without any upstream having drifted. The Wings job pointed the `replace` at `github.com/pelican/wings@main`, which cannot resolve: package `boot` is one of the four hooks and exists only on the fork's `pelican-k8s-hooks` branch, so `go mod tidy` always failed, `|| true` hid it, and the drift tests then aborted on an inconsistent `go.mod` instead of running. The job now checks the tip of the hooks branch — the code the agent is actually built from — tidies without masking errors, warns when the pinned `replace` is behind that tip, and builds and tests against it instead of expecting the build to fail.
- The Panel job grepped the image for the literal string `servers/{uuid}/container/status`, which upstream no longer spells out anywhere since the daemon routes moved into `Route::prefix('/servers/{server:uuid}')->group(...)`; the endpoint itself is unchanged. The three greps are replaced by `hack/check-panel-contract.sh`, which resolves the prefix groups and diffs the whole remote route table, the `Http::daemon` bearer token and base URL, and the `Pelican Wings` response User-Agent check against docs/wings-panel-contract.md. It runs locally too (`PANEL_IMAGE=`, or `PANEL_SRC_DIR=` for a checkout without Docker).

## [0.1.0] - 2026-09-16

First release. Implements ARCHITECTURE.md end to end and was verified on an
OpenShift 4.22 / Kubernetes 1.35 cluster against Pelican Panel v1.0.0-beta38
with the Paper and Vanilla Minecraft eggs.

### Added
- Shim: PTY process supervisor as PID 1 of game containers with a JSON-lines socket protocol, output ring buffer, cgroup v2 stats, orphan reaping and OOM detection; `prepare`, `probe` and `install-run` helpers for init containers and install Jobs.
- Agent: Wings embedded as a library for one server (stock router, websocket, SFTP, filesystem, parser, crash detection, backups, activity) with a shim-backed process environment and a Job-backed installer.
- Operator: `GameServer` reconciler creating the PVC, Services, NetworkPolicy, StatefulSet and install Jobs, driving the agent (power, sync, install), in-place resize, deferred pod recreation, OOM relay, node-loss fencing, scheduled snapshots and Delete/Retain/SnapshotThenDelete finalizers.
- Gateway: Wings node API towards the Panel, agent-facing remote API, JWT re-signing for websockets and signed URLs, websocket proxy, SFTP relay, drift resync.
- Helm charts `pelican-k8s` and `pelican-panel`; CI (build, tests, lint, chart lint, multi-arch images), release and upstream-drift workflows; Renovate.
- Test suites: unit, spike (Paper egg through the agent and shim in Docker), e2e against a cluster, upstream compatibility diffs.

### Known limitations
- Server transfers, Panel mounts, `force_outgoing_ip`, swap, `io_weight`, CPU pinning and disabling the OOM killer are not supported (see docs/compatibility.md).
- Local (`wings` adapter) backups live on the pod's scratch volume and do not survive pod recreation; use the S3 adapter.
- Wings is pinned to a fork branch carrying four opt-in hooks until they are merged upstream.

[Unreleased]: https://github.com/Claiyc/pelican-k8s/compare/v3.0.1...HEAD
[3.0.1]: https://github.com/Claiyc/pelican-k8s/compare/v3.0.0...v3.0.1
[3.0.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.8.0...v3.0.0
[2.8.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.7.5...v2.8.0
[2.7.5]: https://github.com/Claiyc/pelican-k8s/compare/v2.7.4...v2.7.5
[2.7.4]: https://github.com/Claiyc/pelican-k8s/compare/v2.7.3...v2.7.4
[2.7.3]: https://github.com/Claiyc/pelican-k8s/compare/v2.7.2...v2.7.3
[2.7.2]: https://github.com/Claiyc/pelican-k8s/compare/v2.7.1...v2.7.2
[2.7.1]: https://github.com/Claiyc/pelican-k8s/compare/v2.7.0...v2.7.1
[2.7.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.6.0...v2.7.0
[2.6.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.5.0...v2.6.0
[2.6.0-beta1]: https://github.com/Claiyc/pelican-k8s/compare/v2.5.0...v2.6.0-beta1
[2.5.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.4.2...v2.5.0
[2.4.2]: https://github.com/Claiyc/pelican-k8s/compare/v2.4.1...v2.4.2
[2.4.1]: https://github.com/Claiyc/pelican-k8s/compare/v2.4.0...v2.4.1
[2.4.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.3.1...v2.4.0
[2.3.1]: https://github.com/Claiyc/pelican-k8s/compare/v2.3.0...v2.3.1
[2.3.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.2.4...v2.3.0
[2.2.4]: https://github.com/Claiyc/pelican-k8s/compare/v2.2.3...v2.2.4
[2.2.3]: https://github.com/Claiyc/pelican-k8s/compare/v2.2.2...v2.2.3
[2.2.2]: https://github.com/Claiyc/pelican-k8s/compare/v2.2.1...v2.2.2
[2.2.1]: https://github.com/Claiyc/pelican-k8s/compare/v2.2.0...v2.2.1
[2.2.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/Claiyc/pelican-k8s/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/Claiyc/pelican-k8s/compare/v1.1.0...v2.0.0
[2.0.0-beta4]: https://github.com/Claiyc/pelican-k8s/compare/v2.0.0-beta3...v2.0.0-beta4
[2.0.0-beta3]: https://github.com/Claiyc/pelican-k8s/compare/v2.0.0-beta2...v2.0.0-beta3
[2.0.0-beta2]: https://github.com/Claiyc/pelican-k8s/compare/v2.0.0-beta1...v2.0.0-beta2
[2.0.0-beta1]: https://github.com/Claiyc/pelican-k8s/compare/v1.1.0...v2.0.0-beta1
[1.1.0]: https://github.com/Claiyc/pelican-k8s/compare/v1.0.2...v1.1.0
[1.0.2]: https://github.com/Claiyc/pelican-k8s/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/Claiyc/pelican-k8s/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/Claiyc/pelican-k8s/compare/v0.1.1...v1.0.0
[0.1.1]: https://github.com/Claiyc/pelican-k8s/releases/tag/v0.1.1
[0.1.0]: https://github.com/Claiyc/pelican-k8s/releases/tag/v0.1.0
