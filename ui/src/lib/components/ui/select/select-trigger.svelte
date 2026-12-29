<script lang="ts">
	import { Select as SelectPrimitive } from 'bits-ui'
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down'
	import { cn, type WithoutChild } from '#lib/utils.js'

	let {
		ref = $bindable(null),
		class: className,
		children,
		size = 'default',
		...restProps
	}: WithoutChild<SelectPrimitive.TriggerProps> & {
		size?: 'sm' | 'default'
	} = $props()
</script>

<SelectPrimitive.Trigger
	bind:ref
	data-slot="select-trigger"
	data-size={size}
	class={cn(
		'flex h-12 w-full items-center justify-between gap-2 rounded-[12px] border border-input bg-background px-4 text-base whitespace-nowrap text-foreground disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-err data-placeholder:text-muted-foreground data-[size=sm]:h-9.5 data-[size=sm]:px-3 data-[size=sm]:text-sm max-sm:data-[size=sm]:h-11 [&_svg]:pointer-events-none [&_svg]:shrink-0',
		className
	)}
	{...restProps}
>
	{@render children?.()}
	<ChevronDownIcon class="pointer-events-none size-4 text-muted-foreground" />
</SelectPrimitive.Trigger>
