<script lang="ts">
	import { cn } from '#lib/utils.js'

	let {
		timestamp,
		stream,
		message,
		highlighted = false,
		class: className = ''
	}: {
		timestamp?: string
		stream?: 'stdout' | 'stderr' | 'info' | 'warn' | 'err' | string
		message: string
		highlighted?: boolean
		class?: string
	} = $props()

	let streamTone = $derived.by(() => {
		if (stream === 'stderr' || stream === 'err') return 'text-err'
		if (stream === 'warn') return 'text-warn'
		return 'text-log-fg'
	})
</script>

<div
	class={cn(
		'flex items-baseline gap-3 px-3 py-0.5 font-mono text-[12px] leading-[1.6] hover:bg-white/5',
		highlighted && 'bg-warn/15',
		className
	)}
>
	{#if timestamp}
		<span class="shrink-0 text-log-dim select-none">{timestamp}</span>
	{/if}
	{#if stream}
		<span
			class={cn(
				'w-12 shrink-0 text-[11px] uppercase select-none',
				stream === 'stderr' || stream === 'err' ? 'text-err' : 'text-log-dim'
			)}
		>
			{stream}
		</span>
	{/if}
	<span class={cn('min-w-0 break-all whitespace-pre-wrap', streamTone)}>
		{message}
	</span>
</div>
