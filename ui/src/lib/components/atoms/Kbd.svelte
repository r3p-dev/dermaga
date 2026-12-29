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
		'inline-flex items-center rounded-[6px] bg-background px-1.5 py-px font-sans text-xs leading-tight text-muted-foreground',
		className
	)}
>
	{@render children()}
</kbd>
