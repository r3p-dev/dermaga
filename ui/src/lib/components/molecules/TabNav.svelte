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
</script>

<nav
	aria-label={ariaLabel}
	class={cn(
		'flex items-end overflow-x-auto border-b border-border',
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
					'mr-5 inline-flex h-10 shrink-0 items-center gap-1.5 border-b-2 px-0.5 text-[13px] font-medium whitespace-nowrap transition focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
					isActive
						? 'border-primary text-foreground'
						: 'border-transparent text-muted-foreground hover:text-foreground'
				)}
			>
				<span>{item.label}</span>
				{#if item.badge !== undefined}
					<span
						class="rounded-full bg-muted-bg px-1.5 py-px text-[11px] font-medium text-muted-ink tabular-nums"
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
					'mr-5 inline-flex h-10 shrink-0 cursor-pointer items-center gap-1.5 border-b-2 px-0.5 text-[13px] font-medium whitespace-nowrap transition focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
					isActive
						? 'border-primary text-foreground'
						: 'border-transparent text-muted-foreground hover:text-foreground'
				)}
			>
				<span>{item.label}</span>
				{#if item.badge !== undefined}
					<span
						class="rounded-full bg-muted-bg px-1.5 py-px text-[11px] font-medium text-muted-ink tabular-nums"
					>
						{item.badge}
					</span>
				{/if}
			</button>
		{/if}
	{/each}
</nav>
