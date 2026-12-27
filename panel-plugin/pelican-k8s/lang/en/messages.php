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
