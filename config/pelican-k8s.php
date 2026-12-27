<?php

return [
    // Tell users on the console page what is wrong with their server.
    'status_banner' => env('PELICAN_K8S_STATUS_BANNER', true),

    // Warn users on the Backups page that local backups can disappear.
    'backup_warning' => env('PELICAN_K8S_BACKUP_WARNING', true),
];
