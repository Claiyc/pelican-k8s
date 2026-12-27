<?php

namespace Claiyc\PelicanK8s\Livewire;

use App\Models\Server;
use Claiyc\PelicanK8s\Services\Gateway;
use Filament\Actions\Concerns\InteractsWithActions;
use Filament\Actions\Contracts\HasActions;
use Filament\Infolists\Components\RepeatableEntry;
use Filament\Infolists\Components\RepeatableEntry\TableColumn;
use Filament\Infolists\Components\TextEntry;
use Filament\Schemas\Components\Section;
use Filament\Schemas\Concerns\InteractsWithSchemas;
use Filament\Schemas\Contracts\HasSchemas;
use Filament\Schemas\Schema;
use Illuminate\Contracts\View\View;
use Illuminate\Support\Facades\Date;
use Illuminate\Support\Str;
use Livewire\Attributes\Locked;
use Livewire\Component;
use Throwable;

/** The Kubernetes tab of a server: what is wrong with it, and what the cluster made of its settings. */
class ServerDetails extends Component implements HasActions, HasSchemas
{
    use InteractsWithActions;
    use InteractsWithSchemas;

    private const TEXT = 'pelican-k8s::messages.server.';

    #[Locked]
    public Server $server;

    /** @var array<string, mixed> the answer of GET /servers/{uuid} */
    private array $details = [];

    public static function canBeSeenFor(Server $server): bool
    {
        return (user()?->can('view kubernetes') ?? false) && user()->can('view', $server);
    }

    public function render(Gateway $gateway): View
    {
        // Checked on every render: the snapshot only holds the server id, and access can be taken away while the page is open.
        abort_unless(self::canBeSeenFor($this->server), 404);

        try {
            $answer = $gateway->fetch($this->server->node, "/servers/{$this->server->uuid}");
            $this->details = $answer['data'] ?? [];
            $state = match (true) {
                $answer['error'] !== null => 'unreachable',
                $answer['data'] !== null => 'ok',
                $gateway->has($this->server->node, 'problems') => 'missing',
                default => 'outdated',
            };
            // Rendered here, where a failure can still be caught.
            $content = $state === 'ok' ? $this->getSchema('infolist')->toHtml() : '';
        } catch (Throwable $exception) {
            report($exception);
            [$state, $answer, $content] = ['failed', ['error' => null], ''];
        }

        return view('pelican-k8s::server-details', [
            'state' => $state,
            'error' => $answer['error'],
            'problems' => $this->details['problems'] ?? [],
            'content' => $content,
        ]);
    }

    public function infolist(Schema $schema): Schema
    {
        $shrink = $this->details['disk_shrink_refused'] ?? '';
        $pending = array_map(Str::ucfirst(...), array_column($this->details['pending'] ?? [], 'message'));
        $ignored = $this->ignored();

        return $schema->components([
            Section::make(trans(self::TEXT . 'placement'))
                ->columns(['default' => 1, 'md' => 3])
                ->schema([
                    TextEntry::make('node')
                        ->label(trans(self::TEXT . 'node'))
                        ->state(($this->details['node'] ?? '') ?: trans(self::TEXT . 'not_running')),
                    TextEntry::make('class')
                        ->label(trans(self::TEXT . 'class'))
                        ->state($this->details['class'] ?? ''),
                    TextEntry::make('binding')
                        ->label(trans(self::TEXT . 'binding'))
                        ->state($binding = $this->binding())
                        ->visible($binding !== null),
                ]),
            Section::make(trans(self::TEXT . 'resources'))
                ->visible(isset($this->details['resources']))
                ->schema([
                    $this->list('resources', isset($this->details['resources']) ? $this->resources($this->details['resources']) : [], ['resource', 'panel_value', 'limit', 'reserved']),
                    TextEntry::make('shrink')
                        ->label(trans(self::TEXT . 'shrink'))
                        ->state($shrink)
                        ->visible($shrink !== ''),
                ]),
            Section::make(trans(self::TEXT . 'pending'))
                ->visible($pending !== [])
                ->schema([TextEntry::make('pending')->hiddenLabel()->state($pending)->listWithLineBreaks()]),
            Section::make(trans(self::TEXT . 'ignored'))
                ->visible($ignored !== [])
                ->schema([TextEntry::make('ignored')->hiddenLabel()->state($ignored)->listWithLineBreaks()]),
            $this->history(),
            Section::make(trans(self::TEXT . 'conditions'))
                ->description(trans(self::TEXT . 'conditions_help'))
                ->collapsed()
                ->schema([
                    $this->list('conditions', $this->details['conditions'] ?? [], ['type', 'status', 'reason', 'message']),
                ]),
        ]);
    }

    /**
     * @param  array<int, array<string, mixed>>  $rows
     * @param  array<int, string>  $columns  the keys of a row, which are also those of the labels
     */
    private function list(string $name, array $rows, array $columns): RepeatableEntry
    {
        return RepeatableEntry::make($name)
            ->hiddenLabel()
            ->state($rows)
            ->table(array_map(fn (string $column) => TableColumn::make(trans(self::TEXT . $column)), $columns))
            ->schema(array_map(fn (string $column) => TextEntry::make($column)->label(trans(self::TEXT . $column)), $columns));
    }

    private function history(): Section
    {
        $exit = $this->details['last_exit'] ?? null;
        $snapshot = $this->details['last_snapshot'] ?? null;
        $exitText = ($exit['oom_killed'] ?? false) ? 'exit_oom' : 'exit';
        $scheduled = ($this->details['snapshot_schedule'] ?? '') !== '';

        return Section::make(trans(self::TEXT . 'history'))
            ->columns(['default' => 1, 'md' => 2])
            ->visible($exit !== null || $snapshot !== null || $scheduled)
            ->schema([
                TextEntry::make('last_exit')
                    ->label(trans(self::TEXT . 'last_exit'))
                    ->state($exit ? trans(self::TEXT . $exitText, ['code' => $exit['code'], 'time' => $this->time($exit['at'])]) : null)
                    ->visible($exit !== null),
                TextEntry::make('last_snapshot')
                    ->label(trans(self::TEXT . 'last_snapshot'))
                    ->state($snapshot ? $this->time($snapshot) : trans(self::TEXT . 'no_snapshot'))
                    ->visible($snapshot !== null || $scheduled),
            ]);
    }

    private function time(string $time): string
    {
        $time = Date::parse($time)->timezone(user()->timezone ?? config('app.timezone', 'UTC'));

        return $time->isoFormat('lll') . ' (' . $time->diffForHumans() . ')';
    }

    private function binding(): ?string
    {
        $binding = $this->details['binding'] ?? null;

        return match ($binding['kind'] ?? null) {
            'shared_address' => trans_choice(self::TEXT . 'shared_address', $binding['others'], ['address' => $binding['address']]),
            'node_address' => trans(self::TEXT . 'node_address', ['address' => $binding['address'], 'nodes' => implode(', ', $binding['nodes'])]),
            default => null,
        };
    }

    /**
     * @param  array<string, int|null>  $resources
     * @return array<int, array<string, string>>
     */
    private function resources(array $resources): array
    {
        $unlimited = trans(self::TEXT . 'unlimited');
        $percent = fn (int $millicores) => format_number($millicores / 10, precision: 0) . '%';
        $volume = $this->size($resources['volume_bytes'] / 1024 ** 2);

        return [
            [
                'resource' => trans(self::TEXT . 'memory'),
                'panel_value' => $this->server->memory ? $this->size($this->server->memory) : $unlimited,
                'limit' => $this->size($resources['memory_limit_bytes'] / 1024 ** 2),
                'reserved' => $this->size($resources['memory_request_bytes'] / 1024 ** 2),
            ],
            [
                'resource' => trans(self::TEXT . 'cpu'),
                'panel_value' => $this->server->cpu ? $percent($this->server->cpu * 10) : $unlimited,
                'limit' => $resources['cpu_limit_millicores'] === null ? $unlimited : $percent($resources['cpu_limit_millicores']),
                'reserved' => $percent($resources['cpu_request_millicores']),
            ],
            [
                'resource' => trans(self::TEXT . 'disk'),
                'panel_value' => $this->server->disk ? $this->size($this->server->disk) : $unlimited,
                'limit' => $volume,
                'reserved' => trans(self::TEXT . 'also_off', ['size' => $volume]),
            ],
        ];
    }

    /** The Panel sends 1024 as 1024 MiB, whatever unit it shows. In its own unit both sides compare. */
    private function size(int|float $amount): string
    {
        $unit = config('panel.use_binary_prefix') ? 1024 : 1000;

        return convert_bytes_to_readable((int) ($amount * $unit ** 2));
    }

    /**
     * Settings the server has in the Panel that pods have no equivalent for.
     *
     * @return array<int, string>
     */
    private function ignored(): array
    {
        $mounts = $this->server->mounts()->pluck('name');

        return array_values(array_filter([
            $this->server->swap !== 0 ? trans(self::TEXT . 'ignored_swap') : null,
            $this->server->io !== 500 ? trans(self::TEXT . 'ignored_io') : null,
            filled($this->server->threads) ? trans(self::TEXT . 'ignored_threads') : null,
            $mounts->isNotEmpty() ? trans(self::TEXT . 'ignored_mounts', ['names' => $mounts->implode(', ')]) : null,
        ]));
    }
}
