<script lang="ts">
	import { Check, Copy, Eye, EyeOff } from '@lucide/svelte'
	import { cn } from '#lib/utils.js'

	let {
		value,
		masked = false,
		class: className = ''
	}: {
		value: string
		masked?: boolean
		class?: string
	} = $props()

	let copied = $state(false)
	let revealed = $state(false)

	let displayed = $derived(
		masked && !revealed
			? '•'.repeat(Math.min(Math.max(value.length, 8), 24))
			: value
	)

	async function copyToClipboard() {
		try {
			await navigator.clipboard.writeText(value)
			copied = true
			setTimeout(() => {
				copied = false
			}, 1600)
		} catch (err) {
			console.error('Copy failed:', err)
		}
	}
</script>

<span
	class={cn(
		'inline-flex max-w-full items-center gap-1.5 rounded-md border border-border bg-muted/60 px-2 py-1 font-mono text-[12px] text-foreground',
		className
	)}
>
	<span class="truncate">{displayed}</span>
	{#if masked}
		<button
			type="button"
			onclick={() => (revealed = !revealed)}
			aria-label={revealed ? 'Hide value' : 'Reveal value'}
			class="inline-flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition hover:bg-hover hover:text-foreground"
		>
			{#if revealed}
				<EyeOff class="size-3.5" />
			{:else}
				<Eye class="size-3.5" />
			{/if}
		</button>
	{/if}
	<button
		type="button"
		onclick={copyToClipboard}
		aria-label="Copy to clipboard"
		class="inline-flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition hover:bg-hover hover:text-foreground"
	>
		{#if copied}
			<Check class="size-3.5 text-ok" />
		{:else}
			<Copy class="size-3.5" />
		{/if}
	</button>
</span>
