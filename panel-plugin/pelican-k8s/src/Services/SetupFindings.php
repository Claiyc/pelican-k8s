<?php

namespace Claiyc\PelicanK8s\Services;

use App\Models\Node;

/** What will fail later on a node because of how it is set up. */
class SetupFindings
{
    private const DOCS = 'https://github.com/Claiyc/pelican-k8s/blob/master/docs/';

    /**
     * @param  array<string, mixed>  $info  the answer of GET /info
     * @return array<int, array{color: string, heading: string, body: string, docs: string}>
     */
    public static function for(Node $node, array $info): array
    {
        $findings = [];
        $class = $info['default_class'] ?? [];
        $mode = $class['exposure_mode'] ?? null;

        if (($class['found'] ?? true) === false) {
            $findings[] = self::finding('danger', 'class_missing', 'classes.md', ['class' => $class['name'] ?? '']);
        }
        if (Backups::nodeStoresLocally($node)) {
            $findings[] = self::finding('warning', 'local_backups', 'operations.md#backups');
        }
        if ($mode === 'LoadBalancer' && ($info['address_source'] ?? null) === 'nodes') {
            $findings[] = self::finding('warning', 'node_addresses', 'install.md#game-port-exposure');
        }
        if ($mode === 'NodePort' && ($ranges = self::portsOutside($info['node_port_range'] ?? []))) {
            $findings[] = self::finding('warning', 'port_range', 'install.md#game-port-exposure', $ranges);
        }
        if ($node->mounts()->exists()) {
            $findings[] = self::finding('info', 'mounts', 'compatibility.md');
        }

        return $findings;
    }

    /**
     * The range in which users may create allocations, when a part of it cannot be a NodePort.
     *
     * @param  array{from?: int, to?: int}  $nodePorts
     * @return array{panel: string, cluster: string}|null
     */
    private static function portsOutside(array $nodePorts): ?array
    {
        $allocations = config('panel.client_features.allocations');
        $start = (int) $allocations['range_start'];
        $end = (int) $allocations['range_end'];
        $from = $nodePorts['from'] ?? 0;
        $to = $nodePorts['to'] ?? 0;

        if (!$allocations['enabled'] || !$allocations['create_new'] || !$start || !$end || !$from || !$to) {
            return null;
        }

        return $start < $from || $end > $to ? ['panel' => "$start-$end", 'cluster' => "$from-$to"] : null;
    }

    /**
     * @param  array<string, string>  $replace
     * @return array{color: string, heading: string, body: string, docs: string}
     */
    private static function finding(string $color, string $key, string $docs, array $replace = []): array
    {
        return [
            'color' => $color,
            'heading' => trans("pelican-k8s::messages.findings.$key.heading", $replace),
            'body' => trans("pelican-k8s::messages.findings.$key.body", $replace),
            'docs' => self::DOCS . $docs,
        ];
    }
}
