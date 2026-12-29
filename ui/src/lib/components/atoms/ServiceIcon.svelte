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
		'inline-flex shrink-0 items-center justify-center bg-accent-soft text-accent-text',
		size === 'sm' ? 'size-9.5 rounded-[10px]' : 'size-13 rounded-[13px]',
		className
	)}
	aria-hidden="true"
>
	{#if kind === 'database'}
		<Database class={size === 'sm' ? 'size-4.5' : 'size-6.5'} />
	{:else if kind === 'docker'}
		<Layers class={size === 'sm' ? 'size-4.5' : 'size-6.5'} />
	{:else}
		<Box class={size === 'sm' ? 'size-4.5' : 'size-6.5'} />
	{/if}
</span>
