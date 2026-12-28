<script lang="ts">
	import { ChevronLeft, ChevronRight } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'

	let {
		total,
		limit,
		offset,
		onPageChange
	}: {
		total: number
		limit: number
		offset: number
		onPageChange: (nextOffset: number) => void
	} = $props()

	let from = $derived(total === 0 ? 0 : offset + 1)
	let to = $derived(Math.min(offset + limit, total))
	let currentPage = $derived(limit > 0 ? Math.floor(offset / limit) + 1 : 1)
	let totalPages = $derived(
		limit > 0 ? Math.max(1, Math.ceil(total / limit)) : 1
	)
	let canPrev = $derived(offset > 0)
	let canNext = $derived(offset + limit < total)
</script>

<div
	class="flex flex-wrap items-center justify-between gap-3 border-t border-border px-4 py-2.5 text-xs text-muted-foreground"
>
	<span>
		{#if total === 0}
			No items
		{:else}
			Showing <span class="font-medium text-foreground">{from}–{to}</span> of
			<span class="font-medium text-foreground">{total}</span>
		{/if}
	</span>

	<div class="flex items-center gap-1.5">
		<Button
			variant="outline"
			size="icon-xs"
			disabled={!canPrev}
			onclick={() => onPageChange(Math.max(0, offset - limit))}
			aria-label="Previous page"
		>
			<ChevronLeft class="size-3.5" />
		</Button>
		<span class="min-w-10 text-center font-mono text-xs text-foreground">
			{currentPage} / {totalPages}
		</span>
		<Button
			variant="outline"
			size="icon-xs"
			disabled={!canNext}
			onclick={() => onPageChange(offset + limit)}
			aria-label="Next page"
		>
			<ChevronRight class="size-3.5" />
		</Button>
	</div>
</div>
