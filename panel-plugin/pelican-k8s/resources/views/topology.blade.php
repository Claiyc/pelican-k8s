@php
    use App\Enums\ContainerStatus;
    use App\Enums\TablerIcon;
    use Illuminate\Support\Js;

    $text = trans('pelican-k8s::messages.topology');
    $where = fn (?array $pod) => $pod === null ? $text['no_pod'] : ($pod['node'] ?: $text['unplaced']);
@endphp

{{-- While the gateway does not answer the view is hidden, not removed: it keeps its camera and selection. --}}
<div wire:poll.10s.visible style="display: grid; gap: 1rem">
    @if ($failed)
        <x-filament::callout color="danger" :icon="TablerIcon::AlertTriangle" :heading="trans('pelican-k8s::messages.node.failed')" />
    @elseif ($error !== null)
        <x-filament::callout color="danger" :icon="TablerIcon::HeartOff" :heading="trans('pelican-k8s::messages.node.unreachable')" :description="$error" />
    @elseif ($topology === null)
        <x-filament::callout color="gray" :icon="TablerIcon::InfoCircle" :heading="trans('pelican-k8s::messages.node.not_detected')" />
    @endif

    <div wire:key="topology" @style(['display: none' => $topology === null])>
        <div wire:key="topology-data" hidden data-topology="{{ $topology === null ? '' : json_encode($topology, JSON_THROW_ON_ERROR) }}"></div>

        @if ($script !== null)
            <div wire:key="topology-viewer" wire:ignore>
                <div
                    x-data="{
                        unmount: null,
                        async init() {
                            const container = this.$el
                            const root = container.parentElement.parentElement
                            const text = {{ Js::from($text) }}
                            try {
                                const viewer = await import({{ Js::from($script) }})
                                if (container.isConnected) {
                                    this.unmount = viewer.mount(container, root.querySelector('[data-topology]'), text)
                                }
                            } catch (error) {
                                console.error(error)
                                container.textContent = text.failed
                                root.querySelector('details').open = true
                            }
                        },
                        destroy() {
                            this.unmount?.()
                        },
                    }"
                >{{ $text['loading'] }}</div>
            </div>
        @endif

        <details wire:key="topology-list" wire:ignore.self style="margin-top: 1rem">
            <summary style="cursor: pointer">{{ $text['list'] }}</summary>
            <div style="overflow-x: auto; margin-top: 0.5rem">
                <table style="width: 100%; text-align: start; font-size: 0.875rem">
                    <thead>
                        <tr>
                            @foreach (['server', 'state', 'game', 'agent'] as $column)
                                <th scope="col" style="text-align: start; padding: 0.35rem 1rem 0.35rem 0">{{ $text[$column] }}</th>
                            @endforeach
                        </tr>
                    </thead>
                    <tbody>
                        @foreach ($topology['servers'] ?? [] as $server)
                            <tr wire:key="topology-{{ $server['uuid'] }}">
                                <td style="padding: 0.35rem 1rem 0.35rem 0">
                                    @if ($server['url'])
                                        <x-filament::link :href="$server['url']">{{ $server['name'] }}</x-filament::link>
                                    @else
                                        {{ $server['name'] ?: $server['uuid'] }}
                                    @endif
                                    @unless ($server['known'])
                                        <div>{{ $text['unknown_server'] }}</div>
                                    @endunless
                                </td>
                                <td style="padding: 0.35rem 1rem 0.35rem 0">{{ ContainerStatus::tryFrom($server['state'])?->getLabel() ?? $server['state'] }}</td>
                                @foreach (['game', 'agent'] as $kind)
                                    <td style="padding: 0.35rem 1rem 0.35rem 0">
                                        {{ $where($server[$kind]) }}
                                        @if ($server[$kind] !== null && ! $server[$kind]['ready'] && $server[$kind]['message'] !== '')
                                            <div>{{ $server[$kind]['message'] }}</div>
                                        @endif
                                    </td>
                                @endforeach
                            </tr>
                        @endforeach
                    </tbody>
                </table>
            </div>
        </details>
    </div>
</div>
