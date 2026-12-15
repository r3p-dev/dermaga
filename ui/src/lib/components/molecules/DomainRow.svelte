<script lang="ts">
	import { ExternalLink, RefreshCw, ShieldCheck, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../atoms/StatusBadge.svelte'
	import { cn } from '#lib/utils.js'

	let {
		hostname,
		primary = false,
		dnsStatus = 'verified',
		tlsStatus = 'active',
		checking = false,
		onCheck,
		onRemove,
		class: className = ''
	}: {
		hostname: string
		primary?: boolean
		dnsStatus?: 'verified' | 'pending' | 'failed' | string
		tlsStatus?: 'active' | 'pending' | 'failed' | string
		checking?: boolean
		onCheck?: () => void
		onRemove?: () => void
		class?: string
	} = $props()

	function toneFor(status: string): 'ok' | 'warn' | 'err' | 'muted' {
		const s = status.toLowerCase()
		if (s === 'verified' || s === 'active' || s === 'valid' || s === 'ok')
			return 'ok'
		if (s === 'failed' || s === 'error' || s === 'invalid') return 'err'
		if (s === 'pending' || s === 'issuing' || s === 'checking') return 'warn'
		return 'muted'
	}
</script>

<div
	class={cn(
		'flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3 text-[13px] transition last:border-b-0 hover:bg-hover',
		className
	)}
>
	<div class="flex min-w-0 items-center gap-2.5">
		<a
			href={`https://${hostname}`}
			target="_blank"
			rel="noopener noreferrer"
			class="inline-flex items-center gap-1.5 font-mono text-[13px] font-medium text-foreground hover:text-accent-text hover:underline"
		>
			<span class="truncate">{hostname}</span>
			<ExternalLink class="size-3.5 shrink-0 text-muted-foreground" />
		</a>
		{#if primary}
			<StatusBadge label="Primary" tone="accent" dot={false} />
		{/if}
	</div>

	<div class="flex items-center gap-2">
		<StatusBadge label={`DNS · ${dnsStatus}`} tone={toneFor(dnsStatus)} />
		<StatusBadge
			label={`TLS · ${tlsStatus}`}
			tone={toneFor(tlsStatus)}
			dot={false}
		/>
		<ShieldCheck class="sr-only" />
		{#if onCheck}
			<Button
				variant="outline"
				size="sm"
				onclick={onCheck}
				disabled={checking}
				class="h-7 px-2.5 text-xs"
			>
				<RefreshCw class={cn('size-3', checking && 'animate-spin')} />
				<span>Check</span>
			</Button>
		{/if}
		{#if onRemove}
			<Button
				variant="ghost"
				size="icon-sm"
				onclick={onRemove}
				aria-label={`Remove ${hostname}`}
				class="size-7 text-muted-foreground hover:text-err"
			>
				<Trash2 class="size-3.5" />
			</Button>
		{/if}
	</div>
</div>
