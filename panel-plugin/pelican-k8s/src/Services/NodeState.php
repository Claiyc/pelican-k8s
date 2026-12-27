<?php

namespace Claiyc\PelicanK8s\Services;

/** What a node last said about itself. */
final readonly class NodeState
{
    /**
     * @param  array<string, mixed>|null  $info  the last answer of GET /info; null when the node is not a pelican-k8s node or never answered
     * @param  string|null  $error  why the last request failed; $info is then the answer before it
     */
    public function __construct(
        public ?array $info = null,
        public ?string $error = null,
    ) {}

    public function isPelicanK8s(): bool
    {
        return $this->info !== null;
    }
}
