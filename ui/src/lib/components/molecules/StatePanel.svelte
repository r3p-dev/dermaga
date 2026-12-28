<script lang="ts">
	import { AlertCircle, Inbox, Loader2 } from '@lucide/svelte'
	import * as Card from '#lib/components/ui/card/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	let {
		kind,
		title,
		description = '',
		actionLabel,
		onAction
	}: {
		kind: 'loading' | 'empty' | 'error'
		title: string
		description?: string
		actionLabel?: string
		onAction?: () => void
	} = $props()
</script>

<Card.Root
	role={kind === 'error' ? 'alert' : 'status'}
	class="rounded-xl border-border bg-card shadow-(--shadow-panel)"
>
	<Card.Content
		class="flex flex-col items-center justify-center px-6 py-10 text-center"
	>
		<span
			class="mb-3 inline-flex size-9 items-center justify-center rounded-lg {kind ===
			'error'
				? 'bg-err-bg text-err'
				: kind === 'loading'
					? 'bg-accent-soft text-accent-text'
					: 'bg-muted-bg text-muted-ink'}"
		>
			{#if kind === 'loading'}
				<Loader2 class="size-4 animate-spin" />
			{:else if kind === 'error'}
				<AlertCircle class="size-4" />
			{:else}
				<Inbox class="size-4" />
			{/if}
		</span>

		<h3 class="text-sm font-semibold text-foreground">{title}</h3>
		{#if description}
			<p class="mt-1 max-w-md text-[13px] text-muted-foreground">
				{description}
			</p>
		{/if}
		{#if actionLabel && onAction}
			<Button variant="outline" size="sm" onclick={onAction} class="mt-4">
				{actionLabel}
			</Button>
		{/if}
	</Card.Content>
</Card.Root>
