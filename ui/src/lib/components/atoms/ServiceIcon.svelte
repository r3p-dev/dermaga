<script lang="ts">
	import { Box, Database, Layers } from '@lucide/svelte'
	import { cn } from '#lib/utils.js'

	let {
		kind = 'git',
		size = 'md',
		class: className = ''
	}: {
		kind?: 'git' | 'docker' | 'database'
		size?: 'sm' | 'md'
		class?: string
	} = $props()
</script>

<span
	class={cn(
		'inline-flex shrink-0 items-center justify-center rounded-md border border-border bg-muted text-fg2',
		size === 'sm' ? 'size-7' : 'size-9',
		className
	)}
	aria-hidden="true"
>
	{#if kind === 'database'}
		<Database class={size === 'sm' ? 'size-3.5' : 'size-[18px]'} />
	{:else if kind === 'docker'}
		<Layers class={size === 'sm' ? 'size-3.5' : 'size-[18px]'} />
	{:else}
		<Box class={size === 'sm' ? 'size-3.5' : 'size-[18px]'} />
	{/if}
</span>
