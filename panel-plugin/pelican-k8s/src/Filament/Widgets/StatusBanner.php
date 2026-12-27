<?php

namespace Claiyc\PelicanK8s\Filament\Widgets;

use App\Enums\TablerIcon;
use App\Models\Server;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\Problems;
use Filament\Facades\Filament;
use Filament\Widgets\Widget;
use Illuminate\Contracts\View\View;
use Throwable;

/** Tells users on the console page why their server does not start or cannot be reached. */
class StatusBanner extends Widget
{
    protected static bool $isDiscovered = false;

    // A lazy widget would hold a place above the console that is empty for a healthy server.
    protected static bool $isLazy = false;

    protected string $view = 'pelican-k8s::status-banner';

    protected int|string|array $columnSpan = 'full';

    /** The page itself does not wait for the gateway. */
    public bool $loaded = false;

    public static function canView(): bool
    {
        try {
            $server = Filament::getTenant();

            return config('pelican-k8s.status_banner')
                && $server instanceof Server
                && app(Gateway::class)->isPelicanK8s($server->node);
        } catch (Throwable $exception) {
            // The page has to work without the plugin.
            report($exception);

            return false;
        }
    }

    public function load(): void
    {
        $this->loaded = true;
    }

    public function render(): View
    {
        return view($this->view, ['problem' => $this->loaded ? $this->problem() : null]);
    }

    /** @return array{color: string, icon: TablerIcon, text: string}|null */
    private function problem(): ?array
    {
        try {
            // Not a property: the Panel checks access to the page's own server on every request.
            $server = Filament::getTenant();
            // The Panel itself says why such a server cannot be used.
            if (!$server instanceof Server || $server->isInConflictState()) {
                return null;
            }
            $problem = app(Gateway::class)->fetch($server->node, "/servers/$server->uuid")['data']['problems'][0] ?? null;
            $text = $problem ? Problems::text($problem, 'user') : null;

            return $text ? ['color' => Problems::color($problem), 'icon' => Problems::icon($problem), 'text' => $text] : null;
        } catch (Throwable $exception) {
            report($exception);

            return null;
        }
    }
}
