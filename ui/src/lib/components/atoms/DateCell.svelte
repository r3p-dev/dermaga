<script lang="ts">
	let {
		value
	}: {
		value: string | null | undefined
	} = $props()

	function formatOffset(d: Date): string {
		const offsetMin = -d.getTimezoneOffset()
		const sign = offsetMin >= 0 ? '+' : '-'
		const abs = Math.abs(offsetMin)
		const h = Math.floor(abs / 60)
		const m = abs % 60
		return m === 0
			? `GMT${sign}${h}`
			: `GMT${sign}${h}:${String(m).padStart(2, '0')}`
	}

	function formatRelative(d: Date): string {
		const diffSec = Math.round((Date.now() - d.getTime()) / 1000)
		const abs = Math.abs(diffSec)
		const future = diffSec < 0
		if (abs < 60) return future ? 'in seconds' : 'just now'
		const min = Math.round(abs / 60)
		if (min < 60) return future ? `in ${min} min` : `${min} min ago`
		const hr = Math.round(min / 60)
		if (hr < 24) return future ? `in ${hr} h` : `${hr} h ago`
		const days = Math.round(hr / 24)
		return future ? `in ${days} d` : `${days} d ago`
	}

	let parsed = $derived(value ? new Date(value) : null)
	let valid = $derived(parsed !== null && !Number.isNaN(parsed.getTime()))

	let fullText = $derived.by(() => {
		if (!valid || !parsed) return '—'
		const day = parsed.getDate()
		const month = parsed.toLocaleString('en-GB', { month: 'short' })
		const year = parsed.getFullYear()
		const hh = String(parsed.getHours()).padStart(2, '0')
		const mm = String(parsed.getMinutes()).padStart(2, '0')
		return `${day} ${month} ${year}, ${hh}:${mm}`
	})

	let tooltipText = $derived.by(() => {
		if (!valid || !parsed) return ''
		const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || ''
		return `${formatRelative(parsed)} · ${tz} (${formatOffset(parsed)})`
	})
</script>

{#if valid}
	<time
		datetime={parsed?.toISOString()}
		title={tooltipText}
		class="cursor-default text-[12.5px] whitespace-nowrap text-fg2 underline decoration-border decoration-dotted underline-offset-4"
	>
		{fullText}
	</time>
{:else}
	<span class="text-xs text-muted-foreground">—</span>
{/if}
