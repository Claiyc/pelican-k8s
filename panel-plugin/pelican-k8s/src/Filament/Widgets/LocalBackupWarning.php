<?php

namespace Claiyc\PelicanK8s\Filament\Widgets;

use App\Models\Server;
use Claiyc\PelicanK8s\Services\Backups;
use Claiyc\PelicanK8s\Services\Gateway;
use Filament\Facades\Filament;
use Filament\Widgets\Widget;
use Throwable;

/** Tells users on the Backups page that local backups can disappear. */
class LocalBackupWarning extends Widget
{
    protected static bool $isDiscovered = false;

    // The text is fixed, so there is nothing to load later.
    protected static bool $isLazy = false;

    protected string $view = 'pelican-k8s::local-backup-warning';

    protected int|string|array $columnSpan = 'full';

    public static function canView(): bool
    {
        try {
            $server = Filament::getTenant();

            return config('pelican-k8s.backup_warning')
                && $server instanceof Server
                && Backups::atRisk($server)
                && app(Gateway::class)->isPelicanK8s($server->node);
        } catch (Throwable $exception) {
            // The page has to work without the plugin.
            report($exception);

            return false;
        }
    }
}
