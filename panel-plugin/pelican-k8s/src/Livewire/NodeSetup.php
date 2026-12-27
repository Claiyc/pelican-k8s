<?php

namespace Claiyc\PelicanK8s\Livewire;

use App\Models\Node;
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
        try {
            $state = $gateway->state($this->node);
            $findings = $state->isPelicanK8s() ? SetupFindings::for($this->node, $state->info) : [];
        } catch (Throwable $exception) {
            report($exception);
            $state = null;
        }

        return view('pelican-k8s::node-setup', ['state' => $state, 'findings' => $findings]);
    }
}
