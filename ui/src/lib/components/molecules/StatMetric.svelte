<script lang="ts">
	import { cn } from '#lib/utils.js'

	let {
		label,
		value,
		detail,
		percent,
		tone = 'default',
		class: className = ''
	}: {
		label: string
		value: string
		detail?: string
		percent?: number
		tone?: 'default' | 'ok' | 'warn' | 'err'
		class?: string
	} = $props()

	const BAR_COLOR: Record<'default' | 'ok' | 'warn' | 'err', string> = {
		default: 'bg-primary',
		ok: 'bg-ok',
		warn: 'bg-warn',
		err: 'bg-err'
	}
</script>

<div
	class={cn(
		'flex flex-col gap-1.5 rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel)',
		className
	)}
>
	<span class="text-xs font-medium text-muted-foreground">{label}</span>
	<div class="flex items-baseline justify-between gap-2">
		<span
			class="shrink-0 text-xl font-semibold tracking-tight text-foreground tabular-nums"
		>
			{value}
		</span>
		{#if detail}
			<span
				class="min-w-0 truncate font-mono text-xs text-muted-foreground"
				title={detail}
			>
				{detail}
			</span>
		{/if}
	</div>
	{#if percent !== undefined}
		<div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-muted">
			<div
				class={cn('h-full rounded-full transition-all', BAR_COLOR[tone])}
				style:width="{Math.min(100, Math.max(0, percent))}%"
			></div>
		</div>
	{/if}
</div>
