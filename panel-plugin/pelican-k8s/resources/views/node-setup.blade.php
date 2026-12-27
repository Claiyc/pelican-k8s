@php
    use App\Enums\TablerIcon;
@endphp

<div style="display: grid; gap: 1rem">
    @if ($state === null)
        <x-filament::callout color="danger" :icon="TablerIcon::AlertTriangle" :heading="trans('pelican-k8s::messages.node.failed')" />
    @elseif ($state->error !== null)
        <x-filament::callout color="danger" :icon="TablerIcon::HeartOff" :heading="trans('pelican-k8s::messages.node.unreachable')" :description="$state->error" />
    @elseif (! $state->isPelicanK8s())
        <x-filament::callout color="gray" :icon="TablerIcon::InfoCircle" :heading="trans('pelican-k8s::messages.node.not_detected')" />
    @else
        <p>
            {{ trans('pelican-k8s::messages.node.version', ['version' => $state->info['version'] ?? '?']) }}
            &middot;
            {{ trans('pelican-k8s::messages.node.nodes', ['ready' => $state->info['nodes']['ready'] ?? '?', 'total' => $state->info['nodes']['total'] ?? '?']) }}
        </p>

        @foreach ($findings as $finding)
            <x-filament::callout
                :color="$finding['color']"
                :icon="$finding['color'] === 'info' ? TablerIcon::InfoCircle : TablerIcon::AlertTriangle"
                :heading="$finding['heading']"
                :description="$finding['body']"
            >
                <x-slot name="footer">
                    <x-filament::link :href="$finding['docs']" target="_blank" rel="noopener">{{ trans('pelican-k8s::messages.node.docs') }}</x-filament::link>
                </x-slot>
            </x-filament::callout>
        @endforeach

        @if ($serversError !== null)
            <x-filament::callout color="danger" :icon="TablerIcon::AlertTriangle" :heading="trans('pelican-k8s::messages.node.servers_failed')" :description="$serversError" />
        @endif
    @endif
</div>
