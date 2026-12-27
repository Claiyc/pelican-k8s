@php
    use App\Enums\TablerIcon;
    use Claiyc\PelicanK8s\Services\Problems;
    use Illuminate\Support\HtmlString;
@endphp

<div style="display: grid; gap: 1rem" wire:poll.15s>
    @switch ($state)
        @case ('failed')
            <x-filament::callout color="danger" :icon="TablerIcon::AlertTriangle" :heading="trans('pelican-k8s::messages.node.failed')" />
            @break
        @case ('unreachable')
            <x-filament::callout color="danger" :icon="TablerIcon::HeartOff" :heading="trans('pelican-k8s::messages.node.unreachable')" :description="$error" />
            @break
        @case ('outdated')
        @case ('missing')
            <x-filament::callout
                color="warning"
                :icon="TablerIcon::AlertTriangle"
                :heading="trans('pelican-k8s::messages.server.' . $state)"
                :description="trans('pelican-k8s::messages.server.' . $state . '_body')"
            />
            @break
        @default
            @foreach ($problems as $problem)
                <x-filament::callout
                    :color="Problems::color($problem)"
                    :icon="Problems::icon($problem)"
                    :heading="Problems::heading($problem)"
                    :description="Problems::text($problem, 'body')"
                >
                    <x-slot name="footer">
                        <div>
                            <p>{{ Problems::details($problem) }}</p>
                            <x-filament::link :href="Problems::docs($problem)" target="_blank" rel="noopener">{{ trans('pelican-k8s::messages.node.docs') }}</x-filament::link>
                        </div>
                    </x-slot>
                </x-filament::callout>
            @endforeach

            {{ new HtmlString($content) }}
    @endswitch
</div>
