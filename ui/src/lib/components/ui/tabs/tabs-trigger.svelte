<script lang="ts">
	import { Tabs as TabsPrimitive } from 'bits-ui'
	import { cn } from '#lib/utils.js'

	let {
		ref = $bindable(null),
		class: className,
		...restProps
	}: TabsPrimitive.TriggerProps = $props()
</script>

<TabsPrimitive.Trigger
	bind:ref
	data-slot="tabs-trigger"
	class={cn(
		'inline-flex h-12 shrink-0 items-center gap-1.5 border-b-3 border-transparent text-base font-medium whitespace-nowrap text-fg2 hover:text-foreground focus-visible:-outline-offset-3 disabled:pointer-events-none disabled:opacity-50 data-active:border-primary data-active:font-semibold data-active:text-accent-text',
		className
	)}
	{...restProps}
/>
