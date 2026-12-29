<script lang="ts">
	import { Dialog as DialogPrimitive } from 'bits-ui'
	import { cn } from '#lib/utils.js'

	let {
		ref = $bindable(null),
		class: className,
		...restProps
	}: DialogPrimitive.TitleProps = $props()
</script>

<DialogPrimitive.Title
	bind:ref
	data-slot="dialog-title"
	class={cn(
		'min-h-10 pr-13 text-[23px] leading-tight font-bold tracking-[-0.015em] text-foreground',
		className
	)}
	{...restProps}
/>
