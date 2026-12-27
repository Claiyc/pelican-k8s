<?php

namespace Claiyc\PelicanK8s\Services;

use App\Filament\Admin\Resources\Servers\Pages\EditServer;
use App\Filament\Admin\Resources\Servers\Pages\ViewServer;
use App\Models\Server;

/** The gateway's answer to GET /topology, with what the Panel knows about the servers. */
class ClusterTopology
{
    /**
     * @param  array<string, mixed>  $topology  the answer of GET /topology
     * @return array{nodes: array<int, array<string, mixed>>, servers: array<int, array<string, mixed>>}
     */
    public static function forViewer(array $topology): array
    {
        $servers = collect($topology['servers'] ?? []);
        $known = Server::query()->with('node')->whereIn('uuid', $servers->pluck('uuid'))->get()->keyBy('uuid');

        return [
            'nodes' => $topology['nodes'] ?? [],
            'servers' => $servers
                ->map(fn (array $server) => [
                    ...$server,
                    'name' => $known->get($server['uuid'])->name ?? $server['name'],
                    'known' => $known->has($server['uuid']),
                    'url' => self::url($known->get($server['uuid'])),
                ])
                ->sortBy('name', SORT_NATURAL | SORT_FLAG_CASE)
                ->values()
                ->all(),
        ];
    }

    private static function url(?Server $server): ?string
    {
        return match (true) {
            $server === null => null,
            user()?->can('update', $server) => EditServer::getUrl(['record' => $server], panel: 'admin'),
            user()?->can('view', $server) => ViewServer::getUrl(['record' => $server], panel: 'admin'),
            default => null,
        };
    }
}
