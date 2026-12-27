<?php

namespace Claiyc\PelicanK8s\Services;

use App\Enums\TablerIcon;
use Carbon\CarbonInterface;
use Illuminate\Support\Facades\Date;

/** Puts the gateway's problems with a server into words. */
class Problems
{
    /** Where the docs explain a problem. The others are in the troubleshooting table. */
    private const DOCS = [
        'runtime_class_missing' => 'classes.md#sandboxed-runtimes',
        'address_unusable' => 'install.md#game-port-exposure',
        'address_not_working' => 'install.md#game-port-exposure',
        'no_room' => 'classes.md#resources',
        'storage_not_ready' => 'classes.md#storage',
        'out_of_memory' => 'classes.md#resources',
        'moving_to_address' => 'classes.md#planning-addresses-under-local',
    ];

    /** @param array<string, mixed> $problem */
    public static function color(array $problem): string
    {
        return match ($problem['severity'] ?? null) {
            'danger' => 'danger',
            'info' => 'info',
            default => 'warning',
        };
    }

    /** @param array<string, mixed> $problem */
    public static function icon(array $problem): TablerIcon
    {
        return self::color($problem) === 'info' ? TablerIcon::InfoCircle : TablerIcon::AlertTriangle;
    }

    /** @param array<string, mixed> $problem */
    public static function heading(array $problem): string
    {
        return self::text($problem, 'heading') ?? trans('pelican-k8s::messages.problems.unknown', ['code' => $problem['code'] ?? '?']);
    }

    /**
     * What admins or users read about a problem; null for one this version of the plugin does not know.
     *
     * @param  array<string, mixed>  $problem
     * @param  'heading'|'body'|'user'  $for
     */
    public static function text(array $problem, string $for): ?string
    {
        $key = 'pelican-k8s::messages.problems.' . ($problem['code'] ?? '') . ".$for";

        return trans()->has($key) ? trans($key) : null;
    }

    /** @param array<string, mixed> $problem */
    public static function docs(array $problem): string
    {
        return SetupFindings::DOCS . (self::DOCS[$problem['code'] ?? ''] ?? 'operations.md#troubleshooting');
    }

    /**
     * Since when, and what the cluster says about it.
     *
     * @param  array<string, mixed>  $problem
     */
    public static function details(array $problem): string
    {
        $age = trans('pelican-k8s::messages.problems.since', [
            'time' => Date::parse($problem['since'] ?? null)->diffForHumans(syntax: CarbonInterface::DIFF_ABSOLUTE),
        ]);

        return implode(': ', array_filter([$age, $problem['message'] ?? '']));
    }
}
