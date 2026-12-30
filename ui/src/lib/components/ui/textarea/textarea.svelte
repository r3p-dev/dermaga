<script lang="ts">
	import { cn, type WithElementRef, type WithoutChildren } from '#lib/utils.js'
	import type { HTMLTextareaAttributes } from 'svelte/elements'

	let {
		ref = $bindable(null),
		value = $bindable(),
		class: className,
		'data-slot': dataSlot = 'textarea',
		...restProps
	}: WithoutChildren<WithElementRef<HTMLTextareaAttributes>> = $props()
</script>

<textarea
	bind:this={ref}
	data-slot={dataSlot}
	class={cn(
		'field-sizing-content min-h-24 w-full rounded-[12px] border border-input bg-background px-4 py-3 text-base text-foreground placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-err',
		className
	)}
	bind:value
	{...restProps}></textarea>
