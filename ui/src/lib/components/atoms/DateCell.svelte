<script lang="ts">
	import * as Tooltip from '#lib/components/ui/tooltip/index.js'
	import { fullDate, timeAgo } from '#lib/time.js'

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

	let parsed = $derived(value ? new Date(value) : null)
	let valid = $derived(parsed !== null && !Number.isNaN(parsed.getTime()))

	let fullText = $derived(valid && parsed ? fullDate(parsed) : '—')

	let tooltipText = $derived.by(() => {
		if (!valid || !parsed) return ''
		const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || ''
		return `${timeAgo(value!)} · ${tz} (${formatOffset(parsed)})`
	})
</script>

{#if valid}
	<Tooltip.Provider>
		<Tooltip.Root delayDuration={150}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<button
						{...props}
						type="button"
						class="cursor-default rounded-sm text-left whitespace-nowrap max-sm:min-h-11"
					>
						<time datetime={parsed?.toISOString()}>{fullText}</time>
					</button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content>{tooltipText}</Tooltip.Content>
		</Tooltip.Root>
	</Tooltip.Provider>
{:else}
	<span class="text-muted-foreground">—</span>
{/if}
