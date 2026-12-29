# Development

## Building

```bash
make build            # bin/{shim,agent,gateway,operator}
make test             # unit tests with -race
make generate         # deepcopy + CRDs after editing api/v1alpha1 (commit the output)
make images           # docker build of the four images (build/*.Dockerfile)
```

Go 1.27.5 (`go.mod`). Images are multi-arch (`linux/amd64`, `linux/arm64`).
CI builds and pushes both architectures on pushes to master; on a pull
request it builds the images for `linux/amd64` only (for the Trivy scan) and
cross-compiles the binaries for `linux/arm64`. A new push to a pull request
cancels the CI, Contract and CodeQL runs still going for the previous one.

## Tests

| Suite | Command | Needs |
|---|---|---|
| Unit | `go test ./...` | nothing. Covers the shim (supervisor, protocol, cgroup parsing, prepare/probe/install-run), the shim environment against a live supervisor, the Job installer, object rendering and resource mapping, the reconciler (fake client, fake agent) and the gateway (fake Panel, fake agent, fake cluster) |
| Fuzz | `go test -run '^$' -fuzz FuzzDecode ./internal/shim/protocol` (likewise `FuzzHandshake` in the same package, `FuzzWrite` in `internal/shim/ringbuf`, `FuzzVerify` in `internal/gateway/jwtx`) | nothing. The seed corpora also run as ordinary tests under `go test ./...`; CI fuzzes each target for 40s. A crasher lands in the package's `testdata/fuzz/` — commit it as a regression case with the fix |
| Docs | `go test ./test/docs/` | nothing. Fails when a documented `helm install --version` or an example's `targetRevision` names a version the tree does not release, so bumping a chart to a release has to bump the docs in the same change. While `charts/pelican-k8s` is at a pre-release, the docs stay on the last release, the newest `CHANGELOG.md` section without a suffix |
| Supply chain | `go test ./test/supplychain/` | nothing. Asserts every action is SHA-pinned with a version comment, every base image digest-pinned, and that no workflow grants a write token above the job that needs it |
| Upstream | `go test ./test/upstream/` | the pinned Wings module. Diffs Wings' route table, remote client calls and `ProcessEnvironment` against what the gateway and agent handle |
| Spike | `go test -tags spike ./test/spike -v` | Docker and internet. Runs the Paper egg through the agent and the shim in a yolk container against the fake Panel: install, start, done detection, stats, websocket auth, commands, stop, crash restart. CI runs it on every PR and push to master |
| Panel plugin | `hack/test-panel-plugin.sh` | Docker, npm, jq, zip, internet. Packages the plugin like a release, runs the 3D view's own tests (`npm test` in `panel-plugin/topology-viewer`), imports it in the Panel image the chart deploys and renders every page it touches (`panel-plugin/tests/check.php`), also for a Wings node and with the gateway down. The gateway's answers are `info.json`, `servers.json`, `server.json` and `topology.json` in `panel-plugin/tests`, which the gateway's unit tests compare with the real ones. `PANEL_IMAGE=...` tests another Panel version. CI runs it with the contract suite, nightly against `ghcr.io/pelican/panel:latest` |
| Contract (kind) | `hack/e2e-kind.sh` | Docker, kind, helm, kubectl (or `KUBECTL=oc`), internet. Throwaway kind cluster with the **real Pelican Panel** (our chart, SQLite) and pelican-k8s built from the working tree: node registration, import of the Paper egg (`test/contract/egg-paper.yaml`) and server creation through the Panel's own services, install Job, auto-start, the e2e suite below, then Panel-side status, backup, suspension and deletion. CI runs it on every PR (`Contract` workflow) and nightly against `ghcr.io/pelican/panel:latest`, opening an `upstream` issue on failure. `PANEL_IMAGE=... hack/e2e-kind.sh` tests another Panel version, `KEEP=1` keeps the cluster |
| Placement (kind) | `hack/e2e-placement.sh` | Docker, kind, helm, kubectl, internet. Throwaway kind cluster with three workers whose volumes carry no node affinity (local-path provisioner in shared mode), pelican-k8s built from the working tree, the fake Panel (`test/fakepanel/cmd/fakepanel`) and a shell egg (`test/placement/egg`). `test/placement` creates servers through the gateway and checks where the agent pod and the game pod run: start and stop, the agent's node cordoned with and without in-flight work, `preferAgentNode: false`, a drain, either pod deleted while running, a console kept open while the agent pod is deleted, a crash without restart, the agent of a stopped server drained, the allocation-IP node pin, and that `kubectl exec` into a game pod is denied while neither the game process nor a `kubectl debug` container can read the shim token. Nodes are made unfit by cordoning them. `RUNTIME=gvisor` installs `runsc` from a pinned gVisor release on the workers, creates a `gvisor` RuntimeClass, checks it with a smoke pod and sets it as the default class's `runtimeClassName`; the gVisor-only scenarios then check that install Jobs, agent pods and game pods run on gVisor's kernel and that Wings reports memory, and that running out of memory OOM-kills the game container and is relayed to the GameServer, and log the cgroup files inside the sandbox. The gVisor job turns swap off first, since runsc leaves a sandbox's swap unlimited. In both runtimes `TestResizeInPlace` raises a running server's memory limit and has the game allocate above the old limit (runc must resize in place; under gVisor a failed resize must land on a new game pod) and `TestRuntimePerformance` logs rough storage, syscall and compute timings for comparing the two jobs. The chart is installed with `tls.enabled`, so every hop between the components runs over TLS (`TLS=false` turns it off). CI runs it on PRs touching the Go code, the images, the chart or the suite, on pushes to `master`, and nightly (`Placement` workflow), once with runc and once with `RUNTIME=gvisor` on the lifecycle and sandbox scenarios (*Placement on kind (gVisor)*). A failing scenario logs the GameServer status, both pods and the end of their containers' logs. A new push to a pull request cancels its running Placement run. `RUN=TestDrain` runs one scenario, `KEEP=1` keeps the cluster |
| e2e | `go test -tags e2e ./test/e2e -v` | a deployed gateway and one server. Set `PELICAN_E2E_GATEWAY`, `PELICAN_E2E_TOKEN`, `PELICAN_E2E_PANEL_URL`, `PELICAN_E2E_SERVER` (and `PELICAN_E2E_SFTP`, `_SFTP_USER`, `_SFTP_PASSWORD`, `_INSECURE=true`) |

## Dev loop on a cluster

The canonical images are the ones CI publishes to
`ghcr.io/claiyc/pelican-k8s/*` for every commit (`sha-<commit>`, `master`)
and every release (`X.Y.Z`); clusters should run those. For iterating on
unpushed changes against a private registry, `hack/dev-push.sh` builds every image, pushes them with
[crane](https://github.com/google/go-containerregistry/tree/main/cmd/crane)
(works with registries whose TLS the Docker daemon does not trust) and rolls
the Helm release:

```bash
REGISTRY=harbor.example.com/pelican VALUES=my-values.yaml hack/dev-push.sh
```

The operator recreates agent pods with the new agent image at the next safe
point: the process is offline and the agent has no in-flight work (transfers,
backups, installs, active SFTP). Game pods get the new shim when they are next
created.

## Wings as a dependency

The agent imports `github.com/pelican/wings`. Six opt-in hooks are needed
(ARCHITECTURE.md 6.3). Hooks 1 to 5 are upstream since
[pelican/wings#223](https://github.com/pelican/wings/pull/223), hook 6 since
[pelican/wings#264](https://github.com/pelican/wings/pull/264).

1. `server.WithEnvironmentFactory` / `server.WithInstaller` options on the server manager (Docker stays the default)
2. `server.ImageAndStopConfigurable` and `server.Attachable` interfaces for the image, stop configuration and attach calls
3. `server.Installer` interface with the install lock held by `Server.Install`
4. package `boot` exposing the activity database initialisation and the cron scheduler that live under `internal/`
5. `server.WithTransfersIntoExistingServers`, so an incoming transfer fills the agent's (empty, offline) server under its power lock instead of being refused
6. `server.WithRestoreTLSConfig`, the TLS configuration of each backup restore download, so the agent's trust in the gateway follows the internal CA bundle

`go.mod` requires an upstream Wings commit and has no `replace`.

Bumping Wings: `go get github.com/pelican/wings@<commit or tag> && go mod tidy`,
run `go test ./test/upstream/ ./...` and the spike, and update the upstream
basis in `docs/wings-panel-contract.md`. The *Upstream drift* workflow tests
upstream `main` nightly and reports in its summary when the pin is behind it.

A new hook is proposed to pelican/wings as an opt-in change. Until it is
merged, `go.mod` can replace Wings with a fork branch that is upstream `main`
plus that change
(`go mod edit -replace github.com/pelican/wings=<fork module>@<commit> && go mod tidy`);
drop the `replace` (`go mod edit -dropreplace github.com/pelican/wings`) once
it is merged.

## Code map

| Path | Role |
|---|---|
| `internal/shim/supervisor` | PTY process supervisor (PID 1 of the game pod); connects to the agent pod and serves it |
| `internal/shim/protocol` | JSON-lines protocol, token handshake, the agent's listener and client |
| `internal/shim/cgroup` | cgroup v2 and `/proc/net/dev` sampling; `/proc` process sampling where there is no cgroup v2 (gVisor) |
| `internal/shim/prepare` | PVC layout, entrypoint probe, install-run |
| `internal/shim/ringbuf` | the console history buffer |
| `internal/agent/app` | Wings boot sequence without Docker |
| `internal/agent/shimenv` | `environment.ProcessEnvironment` over the shim |
| `internal/agent/installer` | Job-backed `server.Installer` |
| `internal/agent/routes` | agent-only HTTP routes next to Wings' router (probes, `prestop`, `shim`, `activity`, `exit-state`, the incoming-transfer target) |
| `internal/agent/gatewayclient` | the agent's calls to the gateway's install coordination |
| `internal/operator/render` | pure object builders (agent and game StatefulSets, Services, NetworkPolicies, Jobs) and resource mapping |
| `internal/operator/controller` | reconciler, game pod lifecycle and placement (shared LoadBalancer addresses included), install state machine, 1.x migration, finalizer, snapshots |
| `internal/operator/agentclient`, `imageresolve`, `names`, `settings` | the agent's Wings API client, egg image entrypoint and digest lookup, object names, parsing the Panel's settings |
| `internal/operator/certs` | the internal CA and the certificate Secrets the operator issues from it, or the agent Certificates with cert-manager |
| `internal/pki` | certificate issuing, reloading key pairs and CA bundles, the dialer that reaches an agent pod by its certificate name |
| `internal/gateway/panelapi` | Wings API towards the Panel and browsers |
| `internal/gateway/remoteapi` | Panel remote API towards agents |
| `internal/gateway/serversync` | Panel → spec, agent configuration assembly, resync, incoming transfers |
| `internal/gateway/agents`, `store`, `panel` | resolving and proxying to agents, the cluster cache and the gateway's writes, the Panel remote API client |
| `internal/gateway/metallb` | the addresses MetalLB hands out, offered in the Panel's allocation form |
| `internal/gateway/crashwatch` | sets `desired: Stopped` for a server whose process crashed and stayed offline (ARCHITECTURE.md 8.3) |
| `internal/gateway/wsproxy`, `sftprelay`, `jwtx` | websocket relay, SFTP relay, JWT re-signing |
| `panel-plugin/pelican-k8s` | the optional Panel plugin (ARCHITECTURE.md 5.10); `hack/package-panel-plugin.sh` packages it for a release, `hack/publish-panel-plugin.sh` puts it on the branch for the Pelican Hub ([below](#panel-plugin-on-the-pelican-hub)) |
| `panel-plugin/topology-viewer` | the 3D view of the plugin's Topology tab, in JavaScript with three.js. `layout.js` places nodes and pods, `stage.js` draws them, `index.js` is the interface around them. esbuild bundles it into the plugin's `resources/dist/`, which is not committed: `npm ci --ignore-scripts && npm run build` |
| `test/placement`, `hack/e2e-placement.sh`, `hack/kind-placement.yaml` | the placement suite on kind (Tests above; `Placement` workflow) |
| `hack/e2e-kind.sh`, `hack/kind-config.yaml` | the contract suite on kind (Tests above; `Contract` workflow) |

## Panel plugin on the Pelican Hub

The [Pelican Hub](https://pelican.dev/plugins) is the marketplace behind Admin → Plugins → *Browse* in
the Panel. It builds a plugin from a commit of a GitHub branch with `plugin.json` at its root. Each
release that is not a pre-release pushes the packaged plugin to the branch `pelican-hub`, with the Hub's
update feed as `update_url`; the zip on the GitHub release keeps the feed on GitHub. A release that
changes nothing in the plugin, or is older than the version on the branch, adds no commit, so the newest
commit is always the version to submit. The branch is generated: change `panel-plugin/`, not the branch,
and never rewrite it, since the Hub refers to its commits.

The Hub's listing uses the repository `https://github.com/Claiyc/pelican-k8s`, the branch `pelican-hub`
and the slug `pelican-k8s`, which has to equal the plugin's id. Its text is
`panel-plugin/pelican-k8s/README.md`, whose links are absolute for that reason. To release a version
there, sync it from GitHub on the Hub and submit it with a changelog; the Hub's team reviews it before
Panels can install it.

The Hub refuses PHP that runs processes or writes files by itself, and its
[terms](https://pelican.dev/tos) forbid obfuscated code and undisclosed remote calls. So the 3D view is
bundled without minifying, and a new remote call has to be named in the README. `test/panelplugin` checks
what can be checked here.

## Dependencies, security and quality

| What | How | Where to look |
|---|---|---|
| Go modules, GitHub Actions, base images, the 3D view's npm packages | Dependabot PRs, daily, for npm weekly (`.github/dependabot.yml`, Kubernetes libraries grouped) | Pull requests |
| Wings | Pinned by hand to an upstream commit; the nightly *Upstream drift* workflow tests against upstream `main`, reports when the pin is behind it, opens an issue when the pinned commit does not contain the latest Wings release and opens or updates an `upstream` issue when it breaks | Issues labelled `upstream` |
| Pelican Panel | The same workflow runs `hack/check-panel-contract.sh` against the latest Panel image (diffing it with `docs/wings-panel-contract.md`), compares the chart `appVersion` with the latest Panel release and opens an issue | Issues labelled `upstream` |
| Known CVEs in Go dependencies | `govulncheck` in CI on every push and PR; fails when a reachable vulnerability has a fixed version, findings without a fix go to the step summary | CI job *Build and test* |
| CVEs in the container images | Trivy scans all four images on every push, HIGH/CRITICAL, fixed vulnerabilities only, uploaded as SARIF | Security → Code scanning |
| Static analysis | CodeQL (Go, the `security-and-quality` suite) on pushes, PRs and weekly. golangci-lint in CI in two stages (`make lint`): the whole tree must pass the linters in the Makefile's `LINT_GATE`, and code changed since the base branch must pass every linter in `.golangci.yml`. Every finding of every linter on the existing code is uploaded as SARIF and fails nothing (`make lint-all` lists the same locally) | Security → Code scanning, CI job *golangci-lint* |
| Test coverage | The unit tests and the spike (the agent in-process) each write a coverage profile; the CI job *Coverage and quality reports* uploads both to Codecov, which comments on pull requests with the coverage of the changed lines (target 70 %, enforced by the required check *codecov/patch*, `codecov.yml`; the project total is reported only). The kind suites run the images and are not counted | Codecov, coverage badge |
| Maintainability, duplication, complexity, security | SonarQube Cloud, analysed from the same CI job with both coverage profiles and every golangci-lint finding, which it lists next to its own issues (`sonar-project.properties`). The job waits for the quality gate and fails with it, lists the pull request's open issues in its summary, and it is a required check, so a failed gate blocks the merge; pull requests from forks and Dependabot run without the token, skip the analysis and pass | SonarQube Cloud, quality gate badge, CI job *Coverage and quality reports* |
| Review | CodeRabbit reviews pull requests as an advisory reader (`.coderabbit.yaml`); it skips Dependabot and release PRs and blocks nothing | Pull request comments |
| Untrusted-input parsers | Native Go fuzzing of the shim protocol, the output ring buffer and the gateway's JWT verification | CI job *Fuzz* |
| Build inputs | Every GitHub Action is pinned to a commit SHA and every base image to a digest (the trailing comment carries the human-readable version); Dependabot bumps both. `test/supplychain` fails the build if a pin or a least-privilege token scope regresses | `.github/workflows/`, `build/*.Dockerfile` |
| Dependabot alerts and security updates | Enabled on the repository (GitHub advisory database) | Security → Dependabot |
| Supply chain posture | OpenSSF Scorecard weekly with published results | Security → Code scanning, scorecard badge |
| Vulnerability reports | Private vulnerability reporting is enabled (see SECURITY.md) | Security → Advisories |

### Required checks

Branch protection on `master` requires these checks to pass before a pull
request can merge, auto-merge included: *Build and test*, *golangci-lint*,
*Fuzz*, *Spike (agent + shim in Docker)*, *Coverage and quality reports*
(which carries the SonarQube Cloud quality gate), *Helm charts*, *Analyze Go*,
*Panel pinned on kind*, *Panel plugin*, *Placement on kind*, the four *Image vulnerability
scan* jobs, and the checks the code scanning and quality services post:
*CodeQL* and *Trivy* (no new code scanning alert), *codecov/patch* (the
changed lines' coverage target) and *SonarCloud Code Analysis*.

A required check must report on every pull request. *Placement on kind* runs on
every pull request and skips the suite when nothing it builds or drives changed
(a skipped job counts as passed). *SonarCloud Code Analysis* reports only where
the analysis runs, which needs `SONAR_TOKEN`: it is a repository secret and a
Dependabot secret, so Dependabot pull requests are analysed too. A pull request
from a fork gets neither and cannot produce the check, so a maintainer merges
it after checking it otherwise.

### Dependabot auto-merge

The *Dependabot auto-merge* workflow enables GitHub's auto-merge (squash) on
every open Dependabot pull request, major versions included, so each one
merges once the required checks pass and no review thread is open. A failed
check or a conflict keeps the pull request open. Convert a pull request to a
draft to hold it back, or close it to skip the version. Running the workflow by
hand covers every open Dependabot pull request.

The workflow needs the `RELEASE_PR_TOKEN` secret (see [Releases](#releases)),
because a merge made with the default `GITHUB_TOKEN` starts no workflows on
`master`: no images and no release PR update. Merging updates of GitHub Actions
also requires *Workflows* write access on that token.

### Standing Scorecard findings

**Vulnerabilities.** This advisory has no fixed version, and its vulnerable
code is not linked; `test/supplychain` asserts that.

| Advisory | Module | Where the vulnerable code lives |
|---|---|---|
| GO-2026-5932 | `golang.org/x/crypto` | `x/crypto/openpgp`, unmaintained upstream and unsafe by design |

`x/crypto/openpgp` is not in the build graph. `govulncheck` finds no
vulnerability reachable from this code.

**Other checks** need settings outside the tree: *Code-Review* counts
approvals on merged PRs, *CII-Best-Practices* needs a registration at
bestpractices.coreinfrastructure.org, and *Branch-Protection* needs a
fine-grained PAT in `scorecard.yaml` to read classic branch protection rules.

## Releases

Mark the release PR ready and merge it. Nothing else is manual.

- **The release PR.** Whenever something was merged since the last release,
  the `Release PR` workflow keeps a `release: X.Y.Z` PR open on the
  `release/next` branch and rewrites it on every push to master. The PR is
  opened as a draft, and rewriting it leaves the draft state alone, so it
  cannot be merged until a maintainer marks it ready. It runs
  `hack/release-prep.sh`, which writes the `CHANGELOG.md` section from
  GitHub's generated release notes (the PRs merged since the last tag; release
  PRs are left out by `.github/release.yml`) and bumps
  `charts/pelican-k8s/Chart.yaml` and the pinned install commands that
  `test/docs` checks.
- **The version.** A patch release unless you label the release PR
  `release:minor` (a new feature) or `release:major` (a breaking change),
  which updates the release PR straight away. Nothing else decides it: labels
  on the merged PRs and the notes are not read. The labels are not plain
  `minor` and `major` because Dependabot puts a label with either name on its
  own PRs; the `Release PR` workflow deletes those two if they exist. Notes
  written by hand under `## [Unreleased]` are kept above the generated list.
- **A pre-release.** Label the release PR `prerelease` and it becomes a
  pre-release of that version, `X.Y.Z-beta1`. Merging it publishes a GitHub
  pre-release that is not marked latest, pushes the images tagged
  `X.Y.Z-beta1` only (`X.Y` stays on the last release), and pushes the chart
  at that version, which Helm installs only when asked for with `--version`.
  A pre-release leaves the install commands in `README.md` and
  `docs/install.md` on the last release. Once it is published, the `Release`
  workflow starts the `Release PR` workflow, which opens the release PR for
  `X.Y.Z` straight away, even with nothing new merged: the version with no
  suffix and no further bump from labels or notes, with notes covering
  everything since the last release, its pre-releases included. Label that PR
  `prerelease` and it becomes the next pre-release, `X.Y.Z-beta2`, instead,
  once something was merged since `X.Y.Z-beta1`: until then it stays at
  `X.Y.Z`, with a note at the top saying so, and the next merge turns it into
  `X.Y.Z-beta2`. Only the release PR's own label counts.
- **Merging it.** The `Release` workflow sees a chart version on master with
  no tag. It checks that the chart's `version`, `appVersion` and the
  `CHANGELOG.md` section agree, builds and pushes the images
  (`ghcr.io/claiyc/pelican-k8s/{shim,agent,gateway,operator}`, tagged `X.Y.Z`
  and, unless it is a pre-release, `X.Y`), pushes both charts to
  `oci://ghcr.io/claiyc/pelican-k8s/charts`, then tags the commit `vX.Y.Z`
  and publishes the GitHub release with the changelog section as its notes
  and the chart tarballs attached.
- **The Panel chart** is not bumped by a release: bump `charts/pelican-panel`
  in the PR that changes it. Every release pushes it at its current version.
- **CI on the release PR.** PRs opened with the default `GITHUB_TOKEN` start no
  workflows. To run CI on the release PR, add a `RELEASE_PR_TOKEN` secret: a
  fine-grained PAT or GitHub App token with *Contents* and *Pull requests*
  write access to this repository. Either way the workflow runs `test/docs` on
  the prepared tree before pushing it, and the repository setting *Allow
  GitHub Actions to create and approve pull requests* must be on. CI, CodeQL,
  Contract and Placement skip the release PR while it is a draft; marking it ready
  starts them.
- **By hand.** `hack/release-prep.sh [X.Y.Z]` prepares the same change locally
  (`gh` must be logged in for the notes). Pushing a `vX.Y.Z` tag releases
  that tag.
