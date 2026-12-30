<script lang="ts">
	import { Badge } from '#lib/components/ui/badge/index.js'
	import { cn } from '#lib/utils.js'

	type Tone = 'ok' | 'warn' | 'err' | 'muted' | 'accent'

	let {
		label,
		tone,
		pulse = false,
		dot = true,
		class: className = ''
	}: {
		label: string
		tone?: Tone
		pulse?: boolean
		dot?: boolean
		class?: string
	} = $props()

	const OK_LABELS = new Set([
		'live',
		'running',
		'online',
		'healthy',
		'connected',
		'enabled',
		'ok',
		'verified',
		'active'
	])
	const ERR_LABELS = new Set([
		'failed',
		'fail',
		'error',
		'disconnected',
		'crash loop',
		'unhealthy',
		'expired'
	])
	const MUTED_LABELS = new Set([
		'cancelled',
		'inactive',
		'stopped',
		'not deployed',
		'previous release',
		'rolled back',
		'replaced by a newer deploy',
		'production',
		'staging'
	])
	const ACCENT_LABELS = new Set(['new', 'current'])

	let resolvedTone = $derived.by<Tone>(() => {
		if (tone) return tone
		const norm = label.trim().toLowerCase()
		if (OK_LABELS.has(norm) || norm.startsWith('daemon active')) return 'ok'
		if (ERR_LABELS.has(norm)) return 'err'
		if (MUTED_LABELS.has(norm)) return 'muted'
		if (ACCENT_LABELS.has(norm)) return 'accent'
		return 'warn'
	})

	const TONE_CLASSES: Record<Tone, string> = {
		ok: 'bg-ok-bg text-ok',
		warn: 'bg-warn-bg text-warn',
		err: 'bg-err-bg text-err',
		muted: 'bg-muted-bg text-muted-ink',
		accent: 'bg-accent-soft text-accent-text'
	}
</script>

<Badge
	variant="secondary"
	class={cn('gap-1.75 px-2.75', TONE_CLASSES[resolvedTone], className)}
>
	{#if dot}
		<span
			class={cn(
				'size-2 shrink-0 rounded-full bg-current',
				pulse && 'animate-pulse'
			)}
			aria-hidden="true"
		></span>
	{/if}
	<span>{label}</span>
</Badge>
