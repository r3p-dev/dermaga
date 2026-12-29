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

<Card.Root role={kind === 'error' ? 'alert' : 'status'} class="rounded-[20px]">
	<Card.Content
		class="flex flex-col items-center justify-center px-6 py-10 text-center"
	>
		<span
			class="mb-3 inline-flex size-13 items-center justify-center rounded-lg {kind ===
			'error'
				? 'bg-err-bg text-err'
				: kind === 'loading'
					? 'bg-accent-soft text-accent-text'
					: 'bg-muted-bg text-muted-ink'}"
		>
			{#if kind === 'loading'}
				<Loader2 class="size-6 animate-spin" />
			{:else if kind === 'error'}
				<AlertCircle class="size-6" />
			{:else}
				<Inbox class="size-6" />
			{/if}
		</span>

		<h3 class="text-xl font-bold text-foreground">{title}</h3>
		{#if description}
			<p class="mt-1 max-w-md text-fg2">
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
