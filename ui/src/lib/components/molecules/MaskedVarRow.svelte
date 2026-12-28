<script lang="ts">
	import { Copy, Pencil, Trash2 } from '@lucide/svelte'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	let {
		keyName,
		scopeLabel = 'Runtime',
		sourceLabel,
		overridden = false,
		onCopy,
		onEdit,
		onDelete
	}: {
		keyName: string
		scopeLabel?: string
		sourceLabel?: string
		overridden?: boolean
		onCopy: () => void
		onEdit?: () => void
		onDelete?: () => void
	} = $props()
</script>

<Table.Row class="border-border hover:bg-hover">
	<Table.Cell
		class="px-4 py-2.5 font-mono text-[12.5px] font-medium text-foreground"
	>
		{keyName}
		{#if overridden}
			<span
				class="ml-2 font-sans text-[11px] font-normal text-muted-foreground"
			>
				Overridden
			</span>
		{/if}
	</Table.Cell>
	<Table.Cell
		class="px-4 py-2.5 font-mono text-xs tracking-widest text-muted-foreground"
		aria-label="Hidden value"
	>
		••••••••••••
	</Table.Cell>
	<Table.Cell class="hidden px-4 py-2.5 text-xs text-fg2 sm:table-cell">
		{scopeLabel}
	</Table.Cell>
	{#if sourceLabel !== undefined}
		<Table.Cell
			class="hidden px-4 py-2.5 text-xs text-muted-foreground md:table-cell"
		>
			{sourceLabel}
		</Table.Cell>
	{/if}
	<Table.Cell class="px-4 py-2.5 text-right">
		<div class="inline-flex items-center gap-1">
			<Button
				variant="ghost"
				size="icon-xs"
				onclick={onCopy}
				aria-label={`Copy ${keyName}`}
			>
				<Copy class="size-3.5" />
			</Button>
			{#if onEdit}
				<Button
					variant="ghost"
					size="icon-xs"
					onclick={onEdit}
					aria-label={`Edit ${keyName}`}
				>
					<Pencil class="size-3.5" />
				</Button>
			{/if}
			{#if onDelete}
				<Button
					variant="ghost"
					size="icon-xs"
					onclick={onDelete}
					aria-label={`Delete ${keyName}`}
					class="text-err hover:bg-err-bg hover:text-err"
				>
					<Trash2 class="size-3.5" />
				</Button>
			{/if}
		</div>
	</Table.Cell>
</Table.Row>
