# Pelican K8s

Shows in the Panel what only the Kubernetes cluster behind a
[pelican-k8s](https://github.com/Claiyc/pelican-k8s) node knows: why a server
does not start, which Kubernetes node it runs on, and what in the setup will
fail. It is display only and changes neither the cluster nor any Panel data.

**This plugin is only useful with pelican-k8s**, a Kubernetes-native replacement
for Wings. For nodes that run Docker Wings, and their servers, it shows
nothing.

![The Topology tab: Kubernetes nodes as platforms with the servers and agents on them](https://raw.githubusercontent.com/Claiyc/pelican-k8s/master/docs/images/panel-topology-dark.webp)

## What it shows

| Where | What |
|---|---|
| Server → Console | Why the server does not start or cannot be reached, and whether to wait or to ask an administrator |
| Server → Backups | That backups are stored temporarily, when they use the local adapter |
| Admin → Servers | The servers with a problem, above the list |
| Admin → Servers → a server → Kubernetes | Problems, Kubernetes node, resources, pending changes, last exit, volume snapshot and conditions |
| Admin → Nodes → a node → Kubernetes | Gateway version, ready Kubernetes nodes, and problems of the setup |
| Admin → Nodes → a node → Topology | An interactive 3D view of the Kubernetes nodes with the servers and agents on them |

The tabs and the problem list need the role permission *Kubernetes → View*.

## Requirements

- Pelican Panel `1.0.1` or a later 1.x
- A node that runs pelican-k8s. Upgrade its gateway before the plugin: an older
  gateway may not know what the plugin asks for.

## Remote calls

The plugin sends requests to the nodes configured in your Panel and to nothing
else. It reads `/api/pelican-k8s/v1/*` at each node's own address, with that
node's daemon token, the way the Panel itself calls Wings. A node that runs
Docker Wings answers `404`, and the plugin shows nothing for it. There is no
telemetry.

## Source code

The plugin is developed in
[`panel-plugin/`](https://github.com/Claiyc/pelican-k8s/tree/master/panel-plugin)
of the pelican-k8s repository. `resources/dist/topology.js` is the 3D view,
bundled with [three.js](https://threejs.org) by esbuild and not minified; its
source is in
[`panel-plugin/topology-viewer`](https://github.com/Claiyc/pelican-k8s/tree/master/panel-plugin/topology-viewer).

## Help

- [Documentation](https://github.com/Claiyc/pelican-k8s/blob/master/docs/panel.md#9-the-pelican-k8s-plugin-optional)
- [Issues](https://github.com/Claiyc/pelican-k8s/issues)

License: Apache 2.0. three.js is MIT licensed (`LICENSE.three.js`).
