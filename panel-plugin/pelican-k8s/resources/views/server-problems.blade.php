{{-- Without problems the element stays, to load, but takes no space. --}}
<x-filament-widgets::widget class="fi-wi-table" :style="$this->hasProblems() ? '' : 'display: none'" wire:init="load">
    @if ($this->hasProblems())
        {{ $this->table }}
    @endif
</x-filament-widgets::widget>
