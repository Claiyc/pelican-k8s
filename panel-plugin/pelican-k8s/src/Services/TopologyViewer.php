<?php

namespace Claiyc\PelicanK8s\Services;

use Illuminate\Support\Facades\Route;
use Symfony\Component\HttpFoundation\BinaryFileResponse;

/**
 * Serves the 3D view's script (panel-plugin/topology-viewer) from the plugin's own folder. The
 * Panel's asset build may fail during an install, and the plugin has to work without it.
 */
class TopologyViewer
{
    private const FILE = __DIR__ . '/../../resources/dist/topology.js';

    public static function registerRoute(): void
    {
        // The address changes with the content, so that browsers can keep the file. It has no .js at
        // its end, because web servers often look for such files on disk only. The script is public
        // on GitHub, so it needs no login.
        Route::get('/pelican-k8s/topology-viewer/{version}', fn () => new BinaryFileResponse(self::FILE, headers: [
            'Content-Type' => 'text/javascript; charset=utf-8',
            'Cache-Control' => 'public, max-age=31536000, immutable',
        ]))->name('pelican-k8s.topology-viewer');
    }

    public static function url(): string
    {
        return route('pelican-k8s.topology-viewer', ['version' => substr(hash_file('sha256', self::FILE), 0, 16)], absolute: false);
    }
}
