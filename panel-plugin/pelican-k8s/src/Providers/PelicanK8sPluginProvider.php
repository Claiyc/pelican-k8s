<?php

namespace Claiyc\PelicanK8s\Providers;

use App\Enums\HeaderWidgetPosition;
use App\Enums\TablerIcon;
use App\Enums\TabPosition;
use App\Filament\Admin\Resources\Nodes\Pages\EditNode;
use App\Filament\Admin\Resources\Nodes\Pages\ViewNode;
use App\Filament\Server\Resources\Backups\Pages\ListBackups;
use App\Models\Node;
use App\Models\Role;
use Claiyc\PelicanK8s\Filament\Widgets\LocalBackupWarning;
use Claiyc\PelicanK8s\Livewire\NodeSetup;
use Claiyc\PelicanK8s\Livewire\Topology;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\TopologyViewer;
use Filament\Schemas\Components\Livewire as LivewireComponent;
use Filament\Schemas\Components\Tabs\Tab;
use Illuminate\Support\ServiceProvider;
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
        ListBackups::registerCustomHeaderWidgets(HeaderWidgetPosition::Before, LocalBackupWarning::class);
    }

    public function boot(): void
    {
        Livewire::component('pelican-k8s.node-setup', NodeSetup::class);
        Livewire::component('pelican-k8s.topology', Topology::class);
        Livewire::component('pelican-k8s.local-backup-warning', LocalBackupWarning::class);
        TopologyViewer::registerRoute();
    }

    private function nodeTab(): Tab
    {
        return Tab::make('kubernetes')
            ->label(fn () => trans('pelican-k8s::messages.tab'))
            ->icon(TablerIcon::SteeringWheel)
            ->visible(function (Node $record): bool {
                try {
                    return NodeSetup::canBeSeenFor($record) && app(Gateway::class)->isPelicanK8s($record);
                } catch (Throwable $exception) {
                    // The page has to work without the plugin.
                    report($exception);

                    return false;
                }
            })
            ->schema([
                LivewireComponent::make(NodeSetup::class, fn (Node $record) => ['node' => $record])
                    ->key('pelican-k8s-node-setup')
                    ->lazyLoaded()
                    ->columnSpanFull(),
            ]);
    }

    private function topologyTab(): Tab
    {
        return Tab::make('kubernetes-topology')
            ->label(fn () => trans('pelican-k8s::messages.topology.tab'))
            ->icon(TablerIcon::TopologyStar3)
            ->visible(function (Node $record): bool {
                try {
                    return Topology::canBeSeenFor($record) && app(Gateway::class)->has($record, 'topology');
                } catch (Throwable $exception) {
                    // The page has to work without the plugin.
                    report($exception);

                    return false;
                }
            })
            ->schema([
                LivewireComponent::make(Topology::class, fn (Node $record) => ['node' => $record])
                    ->key('pelican-k8s-topology')
                    ->lazyLoaded()
                    ->columnSpanFull(),
            ]);
    }
}
