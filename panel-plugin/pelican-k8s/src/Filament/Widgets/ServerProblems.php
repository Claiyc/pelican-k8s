<?php

namespace Claiyc\PelicanK8s\Filament\Widgets;

use App\Filament\Admin\Resources\Servers\ServerResource;
use App\Models\Node;
use App\Models\Server;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\Problems;
use Filament\Tables\Columns\TextColumn;
use Filament\Tables\Table;
use Filament\Widgets\TableWidget;
use Illuminate\Support\Facades\Date;
use Throwable;

/** Lists the servers with a problem above the admin server list. */
class ServerProblems extends TableWidget
{
    private const ROWS = 10;

    /** The key Filament gives the tab "kubernetes" in the Panel's server form. */
    private const TAB = 'kubernetes::data::tab';

    protected static bool $isDiscovered = false;

    // A lazy widget would hold a place above the list that is empty when no server has a problem.
    protected static bool $isLazy = false;

    protected string $view = 'pelican-k8s::server-problems';

    protected int|string|array $columnSpan = 'full';

    /** The page itself does not wait for the gateways. */
    public bool $loaded = false;

    /** @var array<int, array<string, mixed>>|null */
    private ?array $found = null;

    public static function canView(): bool
    {
        return user()?->can('view kubernetes') ?? false;
    }

    public function load(): void
    {
        $this->loaded = true;
    }

    public function hasProblems(): bool
    {
        return $this->loaded && $this->found() !== [];
    }

    public function table(Table $table): Table
    {
        $more = count($this->found()) - self::ROWS;

        return $table
            ->heading(trans('pelican-k8s::messages.server_problems.heading'))
            ->description($more > 0 ? trans('pelican-k8s::messages.server_problems.more', ['count' => $more]) : null)
            ->records(fn () => array_slice($this->found(), 0, self::ROWS))
            ->paginated(false)
            ->recordUrl(fn (array $record) => $record['url'])
            ->columns([
                TextColumn::make('server')->label(trans('pelican-k8s::messages.server_problems.server')),
                TextColumn::make('problem')
                    ->label(trans('pelican-k8s::messages.server_problems.problem'))
                    ->badge()
                    ->icon(fn (array $record) => $record['icon'])
                    ->color(fn (array $record) => $record['color'])
                    ->tooltip(fn (array $record) => $record['message']),
                TextColumn::make('since')->label(trans('pelican-k8s::messages.server_problems.since'))->since()->dateTimeTooltip(),
            ]);
    }

    /**
     * The worst first, then the oldest.
     *
     * @return array<int, array<string, mixed>>
     */
    private function found(): array
    {
        if (!$this->loaded || !self::canView()) {
            return [];
        }

        return $this->found ??= user()->accessibleNodes()->get()
            ->flatMap(function (Node $node) {
                try {
                    return $this->on($node);
                } catch (Throwable $exception) {
                    // One broken node does not hide the others.
                    report($exception);

                    return [];
                }
            })
            ->sortBy([['rank', 'asc'], ['since', 'asc']])
            ->values()
            ->all();
    }

    /** @return array<int, array<string, mixed>> */
    private function on(Node $node): array
    {
        $problems = collect(app(Gateway::class)->fetch($node, '/servers')['data']['servers'] ?? [])
            ->whereNotNull('problem')
            ->pluck('problem', 'uuid');
        if ($problems->isEmpty()) {
            return [];
        }

        return $node->servers()->whereIn('uuid', $problems->keys())->get()
            ->filter(fn (Server $server) => user()->can('view', $server))
            ->map(fn (Server $server) => [
                'server' => $server->name,
                'url' => ServerResource::getUrl(user()->can('update', $server) ? 'edit' : 'view', ['record' => $server, 'tab' => self::TAB]),
                'problem' => Problems::heading($problem = $problems[$server->uuid]),
                'message' => $problem['message'] ?? '',
                'since' => Date::parse($problem['since'] ?? null),
                'color' => $color = Problems::color($problem),
                'icon' => Problems::icon($problem),
                'rank' => ['danger' => 0, 'warning' => 1, 'info' => 2][$color],
            ])
            ->all();
    }
}
