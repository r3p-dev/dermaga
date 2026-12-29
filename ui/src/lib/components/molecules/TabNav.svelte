<script lang="ts">
	import { cn } from '#lib/utils.js'

	export interface TabItem {
		label: string
		href?: string
		value?: string
		badge?: string | number
	}

	let {
		items,
		activeValue,
		ariaLabel = 'Sections',
		onSelect,
		class: className = ''
	}: {
		items: TabItem[]
		activeValue: string
		ariaLabel?: string
		onSelect?: (value: string) => void
		class?: string
	} = $props()

	const TAB_CLASS =
		'inline-flex max-sm:min-w-11 justify-center h-12.75 shrink-0 items-center gap-1.5 border-b-3 whitespace-nowrap focus-visible:-outline-offset-3'
</script>

<nav
	aria-label={ariaLabel}
	class={cn(
		'flex items-end gap-7 overflow-x-auto border-b border-border',
		className
	)}
>
	{#each items as item (item.value ?? item.href ?? item.label)}
		{@const id = item.value ?? item.href ?? item.label}
		{@const isActive = id === activeValue}
		{#if item.href}
			<a
				href={item.href}
				aria-current={isActive ? 'page' : undefined}
				class={cn(
					TAB_CLASS,
					isActive
						? 'border-primary font-semibold text-accent-text'
						: 'border-transparent font-medium text-fg2 hover:text-foreground'
				)}
			>
				<span>{item.label}</span>
				{#if item.badge !== undefined}
					<span
						class="rounded-full bg-muted-bg px-2 py-px text-xs font-medium text-muted-ink tabular-nums"
					>
						{item.badge}
					</span>
				{/if}
			</a>
		{:else}
			<button
				type="button"
				onclick={() => onSelect?.(id)}
				aria-current={isActive ? 'page' : undefined}
				class={cn(
					TAB_CLASS,
					isActive
						? 'border-primary font-semibold text-accent-text'
						: 'border-transparent font-medium text-fg2 hover:text-foreground'
				)}
			>
				<span>{item.label}</span>
				{#if item.badge !== undefined}
					<span
						class="rounded-full bg-muted-bg px-2 py-px text-xs font-medium text-muted-ink tabular-nums"
					>
						{item.badge}
					</span>
				{/if}
			</button>
		{/if}
	{/each}
</nav>
