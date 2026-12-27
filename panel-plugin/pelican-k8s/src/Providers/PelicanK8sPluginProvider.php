<?php

namespace Claiyc\PelicanK8s\Providers;

use App\Enums\ConsoleWidgetPosition;
use App\Enums\HeaderWidgetPosition;
use App\Enums\TablerIcon;
use App\Enums\TabPosition;
use App\Filament\Admin\Resources\Nodes\Pages\EditNode;
use App\Filament\Admin\Resources\Nodes\Pages\ViewNode;
use App\Filament\Admin\Resources\Servers\Pages\EditServer;
use App\Filament\Admin\Resources\Servers\Pages\ListServers;
use App\Filament\Admin\Resources\Servers\Pages\ViewServer;
use App\Filament\Server\Pages\Console;
use App\Filament\Server\Resources\Backups\Pages\ListBackups;
use App\Models\Node;
use App\Models\Role;
use App\Models\Server;
use Claiyc\PelicanK8s\Filament\Widgets\LocalBackupWarning;
use Claiyc\PelicanK8s\Filament\Widgets\ServerProblems;
use Claiyc\PelicanK8s\Filament\Widgets\StatusBanner;
use Claiyc\PelicanK8s\Livewire\NodeSetup;
use Claiyc\PelicanK8s\Livewire\ServerDetails;
use Claiyc\PelicanK8s\Livewire\Topology;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\TopologyViewer;
use Closure;
use Filament\Schemas\Components\Livewire as LivewireComponent;
use Filament\Schemas\Components\Tabs\Tab;
use Illuminate\Support\ServiceProvider;
use Livewire\Component;
use Livewire\Livewire;
use Throwable;

class PelicanK8sPluginProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->scoped(Gateway::class);

        Role::registerCustomPermissions(['kubernetes' => ['view']]);
        Role::registerCustomModelIcon('kubernetes', TablerIcon::SteeringWheel);

        EditNode::registerCustomTabs(TabPosition::After, $this->nodeTab(), $this->topologyTab());
        ViewNode::registerCustomTabs(TabPosition::After, $this->nodeTab(), $this->topologyTab());
        EditServer::registerCustomTabs(TabPosition::After, $this->serverTab());
        ViewServer::registerCustomTabs(TabPosition::After, $this->serverTab());
        ListServers::registerCustomHeaderWidgets(HeaderWidgetPosition::Before, ServerProblems::class);
        Console::registerCustomWidgets(ConsoleWidgetPosition::AboveConsole, [StatusBanner::class]);
        ListBackups::registerCustomHeaderWidgets(HeaderWidgetPosition::Before, LocalBackupWarning::class);
    }

    public function boot(): void
    {
        Livewire::component('pelican-k8s.node-setup', NodeSetup::class);
        Livewire::component('pelican-k8s.server-details', ServerDetails::class);
        Livewire::component('pelican-k8s.server-problems', ServerProblems::class);
        Livewire::component('pelican-k8s.status-banner', StatusBanner::class);
        Livewire::component('pelican-k8s.topology', Topology::class);
        Livewire::component('pelican-k8s.local-backup-warning', LocalBackupWarning::class);
        TopologyViewer::registerRoute();
    }

    private function nodeTab(): Tab
    {
        return $this->tab(NodeSetup::class, 'pelican-k8s-node-setup')
            ->visible(fn (Node $record) => $this->shows($record, fn () => NodeSetup::canBeSeenFor($record)));
    }

    private function topologyTab(): Tab
    {
        return $this->tab(Topology::class, 'pelican-k8s-topology', 'kubernetes-topology', 'topology.tab', TablerIcon::TopologyStar3)
            ->visible(fn (Node $record) => $this->shows($record, fn () => Topology::canBeSeenFor($record) && app(Gateway::class)->has($record, 'topology')));
    }

    private function serverTab(): Tab
    {
        return $this->tab(ServerDetails::class, 'pelican-k8s-server-details')
            ->visible(fn (Server $record) => $this->shows($record->node, fn () => ServerDetails::canBeSeenFor($record)));
    }

    /** @param class-string<Component> $component */
    private function tab(string $component, string $key, string $name = 'kubernetes', string $label = 'tab', TablerIcon $icon = TablerIcon::SteeringWheel): Tab
    {
        return Tab::make($name)
            ->label(fn () => trans("pelican-k8s::messages.$label"))
            ->icon($icon)
            ->schema([
                LivewireComponent::make($component, fn (Node|Server $record) => [$record instanceof Node ? 'node' : 'server' => $record])
                    ->key($key)
                    ->lazyLoaded()
                    ->columnSpanFull(),
            ]);
    }

    private function shows(Node $node, Closure $allowed): bool
    {
        try {
            return $allowed() && app(Gateway::class)->isPelicanK8s($node);
        } catch (Throwable $exception) {
            // The page has to work without the plugin.
            report($exception);

            return false;
        }
    }
}
