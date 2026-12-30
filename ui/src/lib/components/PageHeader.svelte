<script lang="ts">
	import type { Snippet } from 'svelte'

	let {
		title,
		subtitle,
		subtitleOnPhone = true,
		leading,
		actions
	}: {
		title: string
		subtitle?: string
		subtitleOnPhone?: boolean
		leading?: Snippet
		actions?: Snippet
	} = $props()
</script>

<div class="flex flex-wrap items-center gap-x-4.5 gap-y-3">
	{@render leading?.()}
	<div class="min-w-0 flex-1 basis-60 max-sm:basis-40">
		<h1
			class="text-2xl font-bold tracking-[-0.02em] wrap-anywhere text-foreground sm:text-4xl sm:tracking-tight"
		>
			{title}
		</h1>
		{#if subtitle}
			<p
				class={[
					'wrap-anywhere text-fg2',
					leading ? 'mt-0.5' : 'mt-2 sm:text-lg',
					!subtitleOnPhone && 'max-sm:hidden'
				]}
			>
				{subtitle}
			</p>
		{/if}
	</div>
	{#if actions}
		<div class="flex flex-wrap items-center gap-2.5">
			{@render actions()}
		</div>
	{/if}
</div>
