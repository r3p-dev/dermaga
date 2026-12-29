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

<div class={cn('flex flex-col gap-2', className)}>
	<Label for={forId}>
		{label}
		{#if required}
			<span class="text-err" aria-hidden="true">*</span>
		{/if}
	</Label>
	{@render children()}
	{#if error}
		<p class="text-sm wrap-anywhere text-err" role="alert">{error}</p>
	{:else if hint}
		<p class="text-sm text-muted-foreground">{hint}</p>
	{/if}
</div>
