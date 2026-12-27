<?php

namespace Claiyc\PelicanK8s;

use App\Contracts\Plugins\HasPluginSettings;
use App\Enums\TablerIcon;
use App\Models\Node;
use App\Traits\EnvironmentWriterTrait;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\NodeState;
use Filament\Contracts\Plugin;
use Filament\Forms\Components\Toggle;
use Filament\Infolists\Components\TextEntry;
use Filament\Notifications\Notification;
use Filament\Panel;
use Filament\Schemas\Components\Callout;
use Filament\Schemas\Components\Section;
use Throwable;

class PelicanK8sPlugin implements HasPluginSettings, Plugin
{
    use EnvironmentWriterTrait;

    public function getId(): string
    {
        return 'pelican-k8s';
    }

    public function register(Panel $panel): void
    {
        // Everything is registered through the Panel's page hooks, in the service provider.
    }

    public function boot(Panel $panel): void
    {
        // Nothing to do, see register().
    }

    public function getSettingsFormData(): array
    {
        return [
            'status_banner' => (bool) config('pelican-k8s.status_banner'),
            'backup_warning' => (bool) config('pelican-k8s.backup_warning'),
        ];
    }

    public function getSettingsForm(): array
    {
        $gateway = app(Gateway::class);
        $nodes = user()?->accessibleNodes()->orderBy('name')->get() ?? collect();
        $states = $nodes->mapWithKeys(fn (Node $node) => [$node->id => $gateway->recheck($node)]);

        return [
            Callout::make(trans('pelican-k8s::messages.settings.no_nodes'))
                ->description(trans('pelican-k8s::messages.settings.no_nodes_body'))
                ->icon(TablerIcon::AlertTriangle)
                ->warning()
                ->visible($states->doesntContain(fn (NodeState $state) => $state->isPelicanK8s())),
            Section::make(trans('pelican-k8s::messages.settings.nodes'))
                ->schema($nodes->map(fn (Node $node) => TextEntry::make("node_$node->id")
                    ->label($node->name)
                    ->inlineLabel()
                    ->state(self::describe($states[$node->id])))->all())
                ->visible($nodes->isNotEmpty()),
            Toggle::make('status_banner')
                ->label(trans('pelican-k8s::messages.settings.status_banner'))
                ->helperText(trans('pelican-k8s::messages.settings.status_banner_help')),
            Toggle::make('backup_warning')
                ->label(trans('pelican-k8s::messages.settings.backup_warning'))
                ->helperText(trans('pelican-k8s::messages.settings.backup_warning_help')),
        ];
    }

    public function saveSettings(array $data): void
    {
        // The Panel swallows what this method throws, so a failure has to be reported here.
        try {
            $this->writeToEnvironment([
                'PELICAN_K8S_STATUS_BANNER' => $data['status_banner'] ? 'true' : 'false',
                'PELICAN_K8S_BACKUP_WARNING' => $data['backup_warning'] ? 'true' : 'false',
            ]);
        } catch (Throwable $exception) {
            Notification::make()
                ->title(trans('pelican-k8s::messages.settings.not_saved'))
                ->body($exception->getMessage())
                ->danger()
                ->send();

            return;
        }

        Notification::make()
            ->title(trans('pelican-k8s::messages.settings.saved'))
            ->success()
            ->send();
    }

    private static function describe(NodeState $state): string
    {
        return match (true) {
            $state->isPelicanK8s() => trans('pelican-k8s::messages.settings.detected', ['version' => $state->info['version'] ?? '?']),
            $state->error !== null => trans('pelican-k8s::messages.settings.unknown', ['error' => $state->error]),
            default => trans('pelican-k8s::messages.settings.not_detected'),
        };
    }
}
