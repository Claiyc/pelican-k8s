{{-- Without a problem the element stays, to poll, but takes no space. --}}
<x-filament-widgets::widget :style="$problem ? '' : 'display: none'" wire:init="load" wire:poll.15s="load">
    @if ($problem)
        <x-filament::callout :color="$problem['color']" :icon="$problem['icon']" :heading="$problem['text']" />
    @endif
</x-filament-widgets::widget>
