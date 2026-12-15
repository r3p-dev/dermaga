<script lang="ts">
	import type { Snippet } from 'svelte'
	import { cn } from '#lib/utils.js'

	let {
		href,
		label,
		active = false,
		badge,
		badgeTone = 'warn',
		icon,
		onclick,
		class: className = ''
	}: {
		href: string
		label: string
		active?: boolean
		badge?: string | number
		badgeTone?: 'warn' | 'muted' | 'accent'
		icon?: Snippet
		onclick?: () => void
		class?: string
	} = $props()

	const BADGE_CLASSES = {
		warn: 'bg-warn-bg text-warn',
		muted: 'bg-muted-bg text-muted-ink',
		accent: 'bg-accent-soft text-accent-text'
	}
</script>

<a
	{href}
	{onclick}
	aria-current={active ? 'page' : undefined}
	class={cn(
		'flex h-8 items-center gap-2.5 rounded-md border px-2.5 text-[13px] font-medium transition focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
		active
			? 'border-border bg-card text-foreground shadow-(--shadow-panel)'
			: 'border-transparent text-fg2 hover:bg-hover hover:text-foreground',
		className
	)}
>
	{#if icon}
		<span class="flex size-4 shrink-0 items-center justify-center">
			{@render icon()}
		</span>
	{/if}
	<span class="flex-1 truncate">{label}</span>
	{#if badge !== undefined && badge !== ''}
		<span
			class={cn(
				'inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full px-1.5 text-[11px] font-medium tabular-nums',
				BADGE_CLASSES[badgeTone]
			)}
		>
			{badge}
		</span>
	{/if}
</a>
