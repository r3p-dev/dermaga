<script lang="ts">
	import type { Snippet } from 'svelte'
	import * as Tooltip from '#lib/components/ui/tooltip/index.js'

	// The caller spreads `props` on its button or link, and gives that its accessible name.
	let {
		label,
		side = 'top',
		children
	}: {
		label: string
		side?: 'top' | 'right' | 'bottom' | 'left'
		children: Snippet<[{ props: Record<string, unknown> }]>
	} = $props()
</script>

<Tooltip.Provider>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				{@render children({ props })}
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content {side} sideOffset={6}>{label}</Tooltip.Content>
	</Tooltip.Root>
</Tooltip.Provider>
