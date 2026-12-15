<script lang="ts">
	import { cn } from '#lib/utils.js'
	import type { Snippet } from 'svelte'

	let {
		children,
		class: className = ''
	}: {
		children: Snippet
		class?: string
	} = $props()
</script>

<kbd
	class={cn(
		'inline-flex items-center rounded-[5px] border border-line2 bg-card px-[5px] py-px font-mono text-[11px] leading-tight text-muted-foreground',
		className
	)}
>
	{@render children()}
</kbd>
