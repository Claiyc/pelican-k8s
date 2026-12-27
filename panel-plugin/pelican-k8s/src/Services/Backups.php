<?php

namespace Claiyc\PelicanK8s\Services;

use App\Models\BackupHost;
use App\Models\Node;
use App\Models\Server;
use Illuminate\Database\Eloquent\Builder;

/** Which backups lie on the cluster's scratch storage. */
class Backups
{
    /** The Panel's schema for backups the node stores itself. */
    private const LOCAL = 'wings';

    /** Whether new backups of the node are local. Picks the host like the Panel's InitiateBackupService. */
    public static function nodeStoresLocally(Node $node): bool
    {
        $host = $node->backupHosts()->first() ?? BackupHost::doesntHave('nodes')->first();

        return $host?->schema === self::LOCAL;
    }

    /** Whether the server has a local backup, or its next one would be local. */
    public static function atRisk(Server $server): bool
    {
        return $server->backup_limit > 0 && self::nodeStoresLocally($server->node)
            || $server->backups()->nonFailed()->whereHas('backupHost', fn (Builder $query) => $query->where('schema', self::LOCAL))->exists();
    }
}
