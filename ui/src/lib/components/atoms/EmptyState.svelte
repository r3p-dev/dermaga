<script lang="ts">
	import type { Snippet } from 'svelte'
	import { cn } from '#lib/utils.js'

	let {
		title,
		description,
		icon,
		actions,
		class: className = ''
	}: {
		title: string
		description?: string
		icon?: Snippet
		actions?: Snippet
		class?: string
	} = $props()
</script>

<div
	class={cn(
		'flex flex-col items-center justify-center rounded-[20px] bg-secondary px-6 py-12 text-center',
		className
	)}
>
	{#if icon}
		<div
			class="mb-4 flex size-13 items-center justify-center rounded-lg bg-accent-soft text-accent-text"
		>
			{@render icon()}
		</div>
	{/if}
	<h3 class="text-xl font-bold text-foreground">{title}</h3>
	{#if description}
		<p class="mt-1 max-w-md text-fg2">
			{description}
		</p>
	{/if}
	{#if actions}
		<div class="mt-5 flex flex-wrap items-center justify-center gap-2">
			{@render actions()}
		</div>
	{/if}
</div>
