<?php

namespace Claiyc\PelicanK8s\Livewire;

use App\Models\Node;
use App\Models\Server;
use Claiyc\PelicanK8s\Services\ClusterTopology;
use Claiyc\PelicanK8s\Services\Gateway;
use Claiyc\PelicanK8s\Services\TopologyViewer;
use Illuminate\Contracts\View\View;
use Livewire\Attributes\Locked;
use Livewire\Component;
use Throwable;

/** The Topology tab of a node: which Kubernetes node each server's pods run on. */
class Topology extends Component
{
    #[Locked]
    public Node $node;

    public static function canBeSeenFor(Node $node): bool
    {
        // It names every server of the node, like the Panel's own list of them.
        return NodeSetup::canBeSeenFor($node) && user()->can('viewAny', Server::class);
    }

    public function render(Gateway $gateway): View
    {
        // Checked on every render, as in NodeSetup.
        abort_unless(self::canBeSeenFor($this->node), 404);

        $topology = null;
        $script = null;
        $error = null;
        $failed = false;
        try {
            $answer = $gateway->fetch($this->node, '/topology');
            $error = $answer['error'];
            $topology = $answer['data'] === null ? null : ClusterTopology::forViewer($answer['data']);
            $script = TopologyViewer::url();
        } catch (Throwable $exception) {
            report($exception);
            $topology = null;
            $failed = true;
        }

        return view('pelican-k8s::topology', ['topology' => $topology, 'script' => $script, 'error' => $error, 'failed' => $failed]);
    }
}
