<script lang="ts">
	import type { Snippet } from 'svelte'
	import { cn } from '#lib/utils.js'

	let {
		label,
		value,
		mono = false,
		children,
		class: className = ''
	}: {
		label: string
		value?: string
		mono?: boolean
		children?: Snippet
		class?: string
	} = $props()
</script>

<div
	class={cn(
		'flex items-center justify-between gap-4 border-b border-border py-2.5 last:border-b-0',
		className
	)}
>
	<span class="min-w-0 text-[13px] text-muted-foreground">{label}</span>
	<div
		class={cn(
			'min-w-0 text-right text-[13px] text-foreground',
			mono && 'font-mono text-[12.5px]'
		)}
	>
		{#if children}
			{@render children()}
		{:else if value !== undefined}
			<span class="block truncate">{value}</span>
		{/if}
	</div>
</div>
