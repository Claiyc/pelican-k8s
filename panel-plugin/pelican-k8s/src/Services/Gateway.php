<?php

namespace Claiyc\PelicanK8s\Services;

use App\Models\Node;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Throwable;

/** Asks nodes whether they are pelican-k8s nodes, remembers the answer, and reads their extension API. */
class Gateway
{
    private const PREFIX = '/api/pelican-k8s/v1';

    private const API_VERSION = 1;

    /** Seconds an answer is used, and seconds until a node that did not answer is asked again. */
    private const FRESH = 300;

    private const RETRY = 60;

    /** Seconds fetch() uses an answer. */
    private const FETCH_FRESH = 10;

    /** Seconds a page waits for a node at most. */
    private const TIMEOUT = 3;

    /** @var array<int, true> nodes recheck() has asked in this request */
    private array $rechecked = [];

    /**
     * Whether to show the plugin's elements for a node. A node that was a pelican-k8s node
     * is not asked again here, so that a gateway that is down does not slow the page.
     */
    public function isPelicanK8s(Node $node): bool
    {
        return $this->remembered($node)['info'] !== null || $this->state($node)->isPelicanK8s();
    }

    public function state(Node $node): NodeState
    {
        $entry = $this->remembered($node);
        if ($entry['until'] <= now()->getTimestamp()) {
            $entry = $this->ask($node, $entry['info']);
        }

        return new NodeState($entry['info'], $entry['error']);
    }

    /** Like state(), but takes "not a pelican-k8s node" from the node itself: the gateway may just have been upgraded. */
    public function recheck(Node $node): NodeState
    {
        $entry = $this->remembered($node);
        if ($entry['info'] === null && $entry['error'] === null && !isset($this->rechecked[$node->id])) {
            $this->rechecked[$node->id] = true;
            $entry = $this->ask($node, null);

            return new NodeState($entry['info'], $entry['error']);
        }

        return $this->state($node);
    }

    /** Whether the node's gateway can answer what the capability stands for. A gateway older than the plugin may not. */
    public function has(Node $node, string $capability): bool
    {
        return $this->isPelicanK8s($node) && in_array($capability, $this->remembered($node)['info']['capabilities'] ?? [], true);
    }

    /**
     * Reads a path of the extension API, given without its prefix. Both are null when the gateway answers 404.
     *
     * @return array{data: array<string, mixed>|null, error: string|null}
     */
    public function fetch(Node $node, string $path): array
    {
        $key = $this->key($node) . $path;
        $answer = cache()->get($key);
        if ($answer !== null) {
            return $answer;
        }

        $answer = ['data' => null, 'error' => null];
        try {
            $response = Http::daemon($node)->connectTimeout(self::TIMEOUT)->timeout(self::TIMEOUT)->get(self::PREFIX . $path);
            $data = $response->json();
            if ($response->successful() && is_array($data)) {
                $answer['data'] = $data;
            } elseif (!$response->notFound()) {
                $answer['error'] = 'HTTP ' . $response->status();
            }
        } catch (Throwable $exception) {
            $answer['error'] = self::describe($exception);
        }
        cache()->put($key, $answer, self::FETCH_FRESH);

        return $answer;
    }

    /**
     * @param  array<string, mixed>|null  $last
     * @return array{info: array<string, mixed>|null, error: string|null, until: int}
     */
    private function ask(Node $node, ?array $last): array
    {
        $error = null;
        try {
            $response = Http::daemon($node)->connectTimeout(self::TIMEOUT)->timeout(self::TIMEOUT)->get(self::PREFIX . '/info');
            $info = $response->json();
            if ($response->successful()) {
                // Anything else that answers 200 is not a gateway this plugin knows.
                $last = is_array($info) && ($info['api_version'] ?? null) === self::API_VERSION ? $info : null;
            } elseif ($response->notFound()) {
                $last = null;
            } else {
                $error = 'HTTP ' . $response->status();
            }
        } catch (Throwable $exception) {
            $error = self::describe($exception);
        }

        $entry = [
            'info' => $last,
            'error' => $error,
            'until' => now()->getTimestamp() + ($error === null ? self::FRESH : self::RETRY),
        ];
        cache()->put($this->key($node), $entry, now()->addMonth());

        return $entry;
    }

    /** @return array{info: array<string, mixed>|null, error: string|null, until: int} */
    private function remembered(Node $node): array
    {
        return cache()->get($this->key($node)) ?? ['info' => null, 'error' => null, 'until' => 0];
    }

    private static function describe(Throwable $exception): string
    {
        // curl appends a link to its manual and the URL.
        return Str::limit(preg_replace('/ \(see https:.*$/s', '', $exception->getMessage()), 200);
    }

    /** Another address or token is another node, whose answers do not count for this one. */
    private function key(Node $node): string
    {
        return "pelican-k8s.node.$node->id." . hash('sha256', $node->getConnectionAddress() . '|' . $node->daemon_token);
    }
}
