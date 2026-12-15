<script lang="ts">
	import { cn } from '#lib/utils.js'

	let {
		name,
		label,
		class: className = ''
	}: {
		name: 'blue' | 'green'
		label?: string
		class?: string
	} = $props()

	let displayLabel = $derived(label ?? (name === 'blue' ? 'Blue' : 'Green'))
</script>

<span
	class={cn(
		'inline-flex h-[22px] items-center gap-1.5 rounded-full border border-border bg-card px-2 text-xs font-medium whitespace-nowrap text-fg2',
		className
	)}
>
	<span
		class={cn(
			'size-1.5 shrink-0 rounded-full',
			name === 'blue' ? 'bg-slot-blue' : 'bg-slot-green'
		)}
		aria-hidden="true"
	></span>
	<span>{displayLabel}</span>
</span>
