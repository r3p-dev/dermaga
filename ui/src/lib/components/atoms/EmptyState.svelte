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
		'flex flex-col items-center justify-center rounded-xl border border-dashed border-line2 bg-card/60 px-6 py-12 text-center',
		className
	)}
>
	{#if icon}
		<div
			class="mb-3 flex size-10 items-center justify-center rounded-lg border border-border bg-muted text-fg2"
		>
			{@render icon()}
		</div>
	{/if}
	<h3 class="text-sm font-semibold text-foreground">{title}</h3>
	{#if description}
		<p class="mt-1 max-w-md text-[13px] leading-relaxed text-muted-foreground">
			{description}
		</p>
	{/if}
	{#if actions}
		<div class="mt-4 flex flex-wrap items-center justify-center gap-2">
			{@render actions()}
		</div>
	{/if}
</div>
