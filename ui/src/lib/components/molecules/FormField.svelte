<script lang="ts">
	import type { Snippet } from 'svelte'
	import { Label } from '#lib/components/ui/label/index.js'
	import { cn } from '#lib/utils.js'

	let {
		label,
		forId,
		hint,
		error,
		required = false,
		children,
		class: className = ''
	}: {
		label: string
		forId?: string
		hint?: string
		error?: string
		required?: boolean
		children: Snippet
		class?: string
	} = $props()
</script>

<div class={cn('flex flex-col gap-1.5', className)}>
	<Label for={forId} class="text-xs font-medium text-fg2">
		{label}
		{#if required}
			<span class="text-err" aria-hidden="true">*</span>
		{/if}
	</Label>
	{@render children()}
	{#if error}
		<p class="text-xs wrap-anywhere text-err" role="alert">{error}</p>
	{:else if hint}
		<p class="text-xs leading-snug text-muted-foreground">{hint}</p>
	{/if}
</div>
