<x-filament-widgets::widget>
    <x-filament::callout
        color="warning"
        :icon="\App\Enums\TablerIcon::AlertTriangle"
        :heading="trans('pelican-k8s::messages.backup_warning.heading')"
        :description="trans('pelican-k8s::messages.backup_warning.body')"
    />
</x-filament-widgets::widget>
