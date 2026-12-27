# Pelican K8s

Pelican Panel plugin for [pelican-k8s](https://github.com/Claiyc/pelican-k8s),
a Kubernetes-native backend that replaces Wings. It displays the Kubernetes
status of game servers and nodes in the Panel: `GameServer` conditions,
scheduling, resource requests, configuration errors and cluster topology.

The plugin is read-only. It modifies neither cluster resources nor Panel data.
It has no effect on nodes that run Docker Wings.

![Topology tab: Kubernetes nodes with their game pods and agent pods](https://raw.githubusercontent.com/Claiyc/pelican-k8s/master/docs/images/panel-topology-dark.webp)

## Features

| Location | Function |
|---|---|
| Server → Console | Status banner with the cause of a failed start or an unreachable address |
| Server → Backups | Warning for backups on non-persistent local storage |
| Admin → Servers | List of servers with active problems |
| Admin → Servers → *server* → Kubernetes | Problems, scheduling, resource requests and limits, pending changes, last exit, last volume snapshot, `GameServer` conditions |
| Admin → Nodes → *node* → Kubernetes | Gateway version, node readiness, configuration checks, orphaned `GameServer` resources |
| Admin → Nodes → *node* → Topology | Interactive 3D view of nodes, game pods and agent pods |

## Requirements

- Pelican Panel `^1.0.1`
- At least one node running pelican-k8s, with a gateway version equal to or
  newer than the plugin version

## Permissions

| Permission | Scope |
|---|---|
| *Kubernetes → View* | Kubernetes and Topology tabs, list of servers with problems |
| *Server → View List* | Additionally required for the Topology tab |

Access to the respective node or server is required in addition. Root
administrators have all permissions.

## Configuration

Admin → Plugins → Pelican K8s → Settings:

| Setting | Environment variable | Default |
|---|---|---|
| Server status banner | `PELICAN_K8S_STATUS_BANNER` | `true` |
| Local backup warning | `PELICAN_K8S_BACKUP_WARNING` | `true` |

## Network access

The plugin sends HTTP `GET` requests to `/api/pelican-k8s/v1/*` on the nodes
configured in the Panel, authenticated with the daemon token of the respective
node. It connects to no other host and collects no telemetry.

## Source code

- Plugin: [`panel-plugin/pelican-k8s`](https://github.com/Claiyc/pelican-k8s/tree/master/panel-plugin/pelican-k8s)
- 3D view: [`panel-plugin/topology-viewer`](https://github.com/Claiyc/pelican-k8s/tree/master/panel-plugin/topology-viewer),
  bundled with [three.js](https://threejs.org) by esbuild into
  `resources/dist/topology.js`, not minified

## Support

- [Documentation](https://github.com/Claiyc/pelican-k8s/blob/master/docs/panel.md#9-the-pelican-k8s-plugin-optional)
- [Issue tracker](https://github.com/Claiyc/pelican-k8s/issues)

## License

Apache License 2.0. The bundled three.js is licensed under the MIT License
(`LICENSE.three.js`).
