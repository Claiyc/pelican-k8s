<?php

namespace Claiyc\PelicanK8s\Livewire;

use App\Models\Node;
use App\Models\Server;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\SetupFindings;
use Illuminate\Contracts\View\View;
use Livewire\Attributes\Locked;
use Livewire\Component;
use Throwable;

/** The Kubernetes tab of a node. */
class NodeSetup extends Component
{
    #[Locked]
    public Node $node;

    public static function canBeSeenFor(Node $node): bool
    {
        return (user()?->can('view kubernetes') ?? false) && user()->can('view', $node);
    }

    public function render(Gateway $gateway): View
    {
        // Checked on every render: the snapshot only holds the node id, and access can be taken away while the page is open.
        abort_unless(self::canBeSeenFor($this->node), 404);

        $state = null;
        $findings = [];
        $serversError = null;
        try {
            $state = $gateway->state($this->node);
            if ($state->isPelicanK8s()) {
                // They have names, like the servers in the Panel's own list.
                $servers = user()->can('viewAny', Server::class) ? $gateway->fetch($this->node, '/servers') : ['data' => null, 'error' => null];
                $serversError = $servers['error'];
                $findings = SetupFindings::for($this->node, $state->info, $this->orphans($servers['data']['servers'] ?? []));
            }
        } catch (Throwable $exception) {
            report($exception);
            $state = null;
        }

        return view('pelican-k8s::node-setup', ['state' => $state, 'findings' => $findings, 'serversError' => $serversError]);
    }

    /**
     * Names of servers on the cluster that the Panel does not have on this node.
     *
     * @param  array<int, array<string, mixed>>  $servers
     * @return array<int, string>
     */
    private function orphans(array $servers): array
    {
        $orphans = collect($servers)->where('orphaned', true);
        // The gateway compares only now and then, so the Panel may have the server again.
        $known = $orphans->isEmpty() ? collect() : $this->node->servers()->whereIn('uuid', $orphans->pluck('uuid'))->pluck('uuid');

        return $orphans->whereNotIn('uuid', $known)
            ->map(fn (array $server) => $server['name'] !== '' ? "{$server['name']} ({$server['uuid']})" : $server['uuid'])
            ->values()
            ->all();
    }
}
