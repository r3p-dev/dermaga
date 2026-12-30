<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { Button } from '#lib/components/ui/button/index.js'

	let {
		total,
		limit,
		offset,
		noun = ['item', 'items'],
		onPageChange
	}: {
		total: number
		limit: number
		offset: number
		noun?: [one: string, many: string]
		onPageChange: (nextOffset: number) => void
	} = $props()

	let page = $derived(limit > 0 ? Math.floor(offset / limit) + 1 : 1)
	let pages = $derived(limit > 0 ? Math.max(1, Math.ceil(total / limit)) : 1)

	// First, last and the neighbours of the current page; a gap shows as "…".
	let shown = $derived(
		Array.from({ length: pages }, (_, i) => i + 1).filter(
			(n) =>
				n === 1 ||
				n === pages ||
				Math.abs(n - page) <= 1 ||
				(n <= 3 && page === 1)
		)
	)
</script>

<nav
	aria-label="Pages"
	class="mt-2.5 flex flex-wrap items-center justify-between gap-3 text-sm text-muted-foreground"
>
	<span>
		{#if pages > 1}
			{offset + 1} to {Math.min(offset + limit, total)} of {total.toLocaleString(
				'en-US'
			)}
		{:else}
			{total} {total === 1 ? noun[0] : noun[1]}
		{/if}
	</span>

	<div class="flex items-center gap-1">
		{#if page > 1}
			<Button
				variant="ghost"
				size="icon"
				onclick={() => onPageChange(offset - limit)}
				aria-label="Previous page"
			>
				<Icon name="chevron-left" />
			</Button>
		{/if}
		{#each shown as n, i (n)}
			{#if i > 0 && n - shown[i - 1] > 1}
				<span aria-hidden="true">…</span>
			{/if}
			<Button
				variant="ghost"
				size="icon"
				aria-label={`Page ${n}`}
				aria-current={n === page ? 'page' : undefined}
				onclick={() => onPageChange((n - 1) * limit)}
				class={n === page ? 'bg-accent-soft text-accent-text' : ''}
			>
				{n}
			</Button>
		{/each}
		{#if page < pages}
			<Button
				variant="ghost"
				size="icon"
				onclick={() => onPageChange(offset + limit)}
				aria-label="Next page"
			>
				<Icon name="chevron-right" />
			</Button>
		{/if}
	</div>
</nav>
