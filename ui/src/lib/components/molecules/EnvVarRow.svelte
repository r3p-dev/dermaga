<script lang="ts">
	import { Check, Copy, Eye, EyeOff, Lock, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Badge } from '#lib/components/ui/badge/index.js'
	import { cn } from '#lib/utils.js'

	let {
		name,
		maskedValue = '••••••••••••',
		revealedValue,
		secret = true,
		source,
		onReveal,
		onDelete,
		class: className = ''
	}: {
		name: string
		maskedValue?: string
		revealedValue?: string
		secret?: boolean
		source?: string
		onReveal?: () => Promise<void> | void
		onDelete?: () => void
		class?: string
	} = $props()

	let revealed = $state(false)
	let loading = $state(false)
	let copied = $state(false)

	let displayValue = $derived(
		!secret || revealed ? (revealedValue ?? maskedValue) : maskedValue
	)

	async function toggleReveal() {
		if (revealed) {
			revealed = false
			return
		}
		if (onReveal && revealedValue === undefined) {
			loading = true
			try {
				await onReveal()
			} finally {
				loading = false
			}
		}
		revealed = true
	}

	async function copyValue() {
		const target = revealedValue ?? maskedValue
		if (!target) return
		await navigator.clipboard.writeText(target)
		copied = true
		setTimeout(() => {
			copied = false
		}, 1500)
	}
</script>

<div
	class={cn(
		'flex items-center justify-between gap-4 border-b border-border px-4 py-2.5 text-[13px] transition hover:bg-hover last:border-b-0',
		className
	)}
>
	<div class="flex min-w-0 items-center gap-2.5">
		<span class="truncate font-mono text-[12.5px] font-medium text-foreground">
			{name}
		</span>
		{#if secret}
			<Lock class="size-3 shrink-0 text-muted-foreground" aria-label="Secret" />
		{/if}
		{#if source}
			<Badge
				variant="outline"
				class="h-5 rounded-full border-border bg-muted px-2 text-[11px] font-normal text-muted-foreground"
			>
				{source}
			</Badge>
		{/if}
	</div>

	<div class="flex min-w-0 items-center gap-2">
		<span class="max-w-[260px] truncate font-mono text-[12.5px] text-fg2">
			{displayValue}
		</span>
		{#if secret}
			<Button
				variant="ghost"
				size="icon-sm"
				onclick={toggleReveal}
				disabled={loading}
				aria-label={revealed ? `Hide ${name}` : `Reveal ${name}`}
			>
				{#if revealed}
					<EyeOff class="size-3.5" />
				{:else}
					<Eye class="size-3.5" />
				{/if}
			</Button>
		{/if}
		{#if !secret || revealedValue !== undefined}
			<Button
				variant="ghost"
				size="icon-sm"
				onclick={copyValue}
				aria-label={`Copy ${name}`}
			>
				{#if copied}
					<Check class="size-3.5 text-ok" />
				{:else}
					<Copy class="size-3.5" />
				{/if}
			</Button>
		{/if}
		{#if onDelete}
			<Button
				variant="ghost"
				size="icon-sm"
				onclick={onDelete}
				aria-label={`Delete ${name}`}
				class="text-muted-foreground hover:text-err"
			>
				<Trash2 class="size-3.5" />
			</Button>
		{/if}
	</div>
</div>
