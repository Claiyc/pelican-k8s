<?php

return [
    'tab' => 'Kubernetes',

    'backup_warning' => [
        'heading' => 'Backups of this server are stored temporarily',
        'body' => 'They can disappear, for example during maintenance. Download the ones you want to keep.',
    ],

    'node' => [
        'version' => 'pelican-k8s :version',
        'nodes' => 'Kubernetes nodes ready: :ready of :total',
        'unreachable' => 'The pelican-k8s gateway did not answer',
        'not_detected' => 'This node no longer answers as a pelican-k8s node',
        'failed' => 'The Kubernetes details could not be loaded. The Panel log has the error.',
        'docs' => 'Documentation',
    ],

    'topology' => [
        'tab' => 'Topology',
        'canvas' => '3D view of the Kubernetes nodes and the servers on them. The list below has the same content.',
        'loading' => 'Loading the 3D view…',
        'failed' => 'The 3D view could not be started. It needs a browser with WebGL. The list below has the same content.',
        'empty' => 'The cluster has no nodes',
        'search' => 'Find a server',
        'zoom_in' => 'Zoom in (Ctrl + mouse wheel)',
        'zoom_out' => 'Zoom out (Ctrl + mouse wheel)',
        'reset' => 'Show everything',
        'fullscreen' => 'Full screen',
        'close' => 'Close',
        'running' => 'Running',
        'changing' => 'Starting or stopping',
        'blocked' => 'Cannot run',
        'game' => 'Game server',
        'agent' => 'Agent',
        'height' => 'Height: reserved memory',
        'unplaced' => 'Waiting for a node',
        'no_pod' => 'Not running',
        'node_gone' => 'No longer in the cluster',
        'node_not_ready' => 'Not ready',
        'node_cordoned' => 'Cordoned',
        'node_pods' => 'Game servers: :games · Agents: :agents',
        'node_memory' => ':reserved of :total memory reserved by servers',
        'reserves' => 'reserves :memory',
        'unknown_server' => 'This server is not in the Panel.',
        'open_server' => 'Open server',
        'list' => 'Show as a list',
        'server' => 'Server',
        'state' => 'State',
    ],

    'findings' => [
        'class_missing' => [
            'heading' => 'The default class ":class" does not exist',
            'body' => 'Servers without a class of their own cannot start. Create the GameServerClass or change defaultClass.name in the chart.',
        ],
        'local_backups' => [
            'heading' => 'Backups of this node are stored on the cluster, temporarily',
            'body' => 'They are lost when a server\'s agent pod is recreated or moves, which an upgrade of pelican-k8s does. Add an S3 backup host and assign it to this node.',
        ],
        'node_addresses' => [
            'heading' => 'The Panel offers the addresses of the Kubernetes nodes for allocations',
            'body' => 'Servers of the default class get a LoadBalancer, which usually cannot use those addresses. Set gateway.externalIPs, or turn on gateway.metallb.discoverPools with MetalLB.',
        ],
        'port_range' => [
            'heading' => 'Users can create allocations on ports that do not work',
            'body' => 'The Panel creates them on ports :panel, but the default class uses NodePort, which only allows :cluster. Change the range in the Panel settings. If your cluster allows other ports, set gateway.nodePortRange.',
        ],
        'mounts' => [
            'heading' => 'Mounts are assigned to this node',
            'body' => 'pelican-k8s does not support Panel mounts, so they have no effect here.',
        ],
    ],

    'settings' => [
        'nodes' => 'Nodes',
        'no_nodes' => 'No pelican-k8s node found',
        'no_nodes_body' => 'The plugin asks every node for /api/pelican-k8s/v1/info with the node\'s own token. A gateway older than the plugin does not know that address.',
        'detected' => 'pelican-k8s :version',
        'not_detected' => 'not pelican-k8s',
        'unknown' => 'did not answer (:error)',
        'backup_warning' => 'Local backup warning',
        'backup_warning_help' => 'Tells users on the Backups page that local backups can disappear.',
        'saved' => 'Settings saved',
        'not_saved' => 'Settings not saved',
    ],
];
