<?php

return [
    'tab' => 'Kubernetes',

    'backup_warning' => [
        'heading' => 'Backups of this server are stored temporarily',
        'body' => 'They can disappear, for example during maintenance. Download the ones you want to keep.',
    ],

    // Per problem code of the gateway: what admins read, and what users read on the console page.
    'problems' => [
        'node_lost' => [
            'heading' => 'The Kubernetes node of this server does not respond',
            'body' => 'The server stays down until the node is back, or until its pods are moved to another one.',
            'user' => 'The machine your server runs on does not respond. An administrator needs to look at this.',
        ],
        'runtime_class_missing' => [
            'heading' => 'The RuntimeClass of this server does not exist',
            'body' => 'The server cannot start. Install the runtime on the cluster, or change runtimeClassName in the GameServerClass.',
            'user' => 'Your server cannot start. An administrator needs to look at this.',
        ],
        'address_unusable' => [
            'heading' => 'The server cannot start with its port',
            'body' => 'The cluster refuses the port of the allocation as a NodePort. Assign an allocation inside the NodePort range, or use a class with another exposure mode.',
            'user' => 'Your server cannot start because its address is not usable. An administrator needs to change it.',
        ],
        'image_pull_failed' => [
            'heading' => 'The Docker image cannot be pulled',
            'body' => 'Correct the image on the Environment Configuration tab, or give the Kubernetes nodes access to the registry. The cluster keeps trying.',
            'user' => 'The server\'s Docker image cannot be downloaded. Check the image on the Startup page or contact an administrator.',
        ],
        'agent_not_running' => [
            'heading' => 'The agent of this server is not running',
            'body' => 'Console, files, backups and power actions do not work. A running game keeps running.',
            'user' => 'Console, files and backups are unavailable. An administrator needs to look at this.',
        ],
        'address_not_working' => [
            'heading' => 'Players cannot connect: the address does not work',
            'body' => 'The server itself can run. Use an allocation that the cluster can serve with this class, or correct the exposure settings of the GameServerClass.',
            'user' => 'Players cannot connect: the server\'s address does not work. An administrator needs to look at this.',
        ],
        'no_room' => [
            'heading' => 'No Kubernetes node has room for this server',
            'body' => 'It starts once there is room. Stop other servers, lower the limits of this one, or add capacity.',
            'user' => 'Your server is waiting for free capacity and starts on its own once there is some. If this lasts, contact an administrator.',
        ],
        'storage_not_ready' => [
            'heading' => 'The volume of this server is not ready',
            'body' => 'The server cannot start without it. Check the storage class and the volume\'s events.',
            'user' => 'Your server is waiting for its storage. If this lasts, contact an administrator.',
        ],
        'start_hangs' => [
            'heading' => 'The start takes longer than usual',
            'body' => 'The game pod exists, but the server process has not started in it. Check the events and logs of the pod.',
            'user' => 'The start takes longer than usual. If this lasts, contact an administrator.',
        ],
        'out_of_memory' => [
            'heading' => 'The server stopped because it ran out of memory',
            'body' => 'Raise its memory limit, or lower what the game may use, before the next start.',
            'user' => 'The server stopped because it ran out of memory.',
        ],
        'moving_to_address' => [
            'heading' => 'The server restarts on the Kubernetes node of its address',
            'body' => 'It shares the address with other servers, which only works on one node. This happens by itself.',
            'user' => 'Your server is being restarted to keep its address reachable.',
        ],
        'unknown' => 'Problem ":code". The gateway is newer than the plugin; update the plugin for a description.',
        'since' => 'For :time',
    ],

    'server_problems' => [
        'heading' => 'Servers with problems',
        'server' => 'Server',
        'problem' => 'Problem',
        'since' => 'Since',
        'more' => 'and :count more',
    ],

    'server' => [
        'missing' => 'This server does not exist on the cluster',
        'missing_body' => 'The gateway creates it at its next synchronization with the Panel. If it stays like this, look at the gateway\'s log.',
        'outdated' => 'The gateway is too old to report the state of servers',
        'outdated_body' => 'Upgrade pelican-k8s on the cluster to the version of this plugin.',
        'placement' => 'Where it runs',
        'node' => 'Kubernetes node',
        'not_running' => 'none, the server is off',
        'class' => 'GameServerClass',
        'binding' => 'Bound by its address',
        'shared_address' => '{0} Runs where :address is announced|{1} Shares :address with one other server and runs where that address is announced|[2,*] Shares :address with :count other servers and runs where that address is announced',
        'node_address' => ':address belongs to :nodes',
        'resources' => 'What it gets',
        'resource' => 'Resource',
        'panel_value' => 'Panel',
        'limit' => 'Limit on the cluster',
        'reserved' => 'Reserved while it is on',
        'memory' => 'Memory',
        'cpu' => 'CPU',
        'disk' => 'Disk',
        'unlimited' => 'unlimited',
        'also_off' => ':size, also while it is off',
        'shrink' => 'Disk not reduced',
        'pending' => 'Applies once the server stops',
        'ignored' => 'No effect on Kubernetes',
        'ignored_swap' => 'Swap',
        'ignored_io' => 'Block IO weight',
        'ignored_threads' => 'CPU pinning',
        'ignored_mounts' => 'Mounts: :names',
        'history' => 'History',
        'last_exit' => 'Last exit',
        'exit' => 'Exit code :code, :time',
        'exit_oom' => 'Out of memory (exit code :code), :time',
        'last_snapshot' => 'Last volume snapshot',
        'no_snapshot' => 'none yet',
        'conditions' => 'Conditions',
        'conditions_help' => 'What the operator reports in the status of the GameServer.',
        'type' => 'Condition',
        'status' => 'Status',
        'reason' => 'Reason',
        'message' => 'Message',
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
        'orphans' => [
            'heading' => '{1} One server exists on the cluster, but not in the Panel|[2,*] :count servers exist on the cluster, but not in the Panel',
            'body' => ':names. They keep their volume and their address until their GameServer is deleted with kubectl.',
        ],
        'outdated' => [
            'heading' => 'The gateway is older than the plugin',
            'body' => 'The state of servers is not shown until pelican-k8s is upgraded on the cluster.',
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
        'status_banner' => 'Server status banner',
        'status_banner_help' => 'Tells users on the console page when their server cannot start or cannot be reached, and why.',
        'backup_warning' => 'Local backup warning',
        'backup_warning_help' => 'Tells users on the Backups page that local backups can disappear.',
        'saved' => 'Settings saved',
        'not_saved' => 'Settings not saved',
    ],
];
