<?php

return [
    // Warn users on the Backups page that local backups can disappear.
    'backup_warning' => env('PELICAN_K8S_BACKUP_WARNING', true),
];
