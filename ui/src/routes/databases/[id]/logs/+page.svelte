<script lang="ts">
	import { onMount } from 'svelte'
	import { getDatabaseLogSummary, streamDatabaseLogs } from '#lib/api.js'
	import { databaseLines, databaseWorkspace } from '#lib/database.js'
	import { parseLines } from '#lib/logs.js'
	import { pollVisible } from '#lib/poll.js'
	import type { DatabaseLogSummary } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FilterMenu from '#lib/components/molecules/FilterMenu.svelte'
	import FindInput from '#lib/components/molecules/FindInput.svelte'
	import FollowSwitch from '#lib/components/molecules/FollowSwitch.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import LogBox from '#lib/components/organisms/LogBox.svelte'

	const db = databaseWorkspace().detail.database

	// The page keeps this many lines, so a busy database does not fill the browser.
	const KEEP = 5000

	type Since = 'today' | '1h' | '7d'
	const SINCE = [
		['today', 'Today'],
		['1h', 'Last hour'],
		['7d', 'Last 7 days']
	] as const
	const PERIOD = {
		today: 'today',
		'1h': 'in the last hour',
		'7d': 'in the last 7 days'
	}

	let since = $state<Since>('today')
	let level = $state<'all' | 'err'>('all')
	let find = $state('')
	let follow = $state(true)
	let raw = $state.raw<string[]>([])
	let counted = $state<DatabaseLogSummary | null>(null)
	let error = $state<string | null>(null)
	let log = $state<LogBox | null>(null)

	async function count() {
		const wanted = since
		try {
			const next = await getDatabaseLogSummary(db.id, wanted)
			if (wanted === since) counted = next
		} catch {
			// The lines themselves say it when the log cannot be read.
		}
	}

	let stop: (() => void) | undefined
	function listen() {
		stop?.()
		raw = []
		error = null
		counted = null
		count()
		// Lines come one event at a time: show them together, once per frame.
		let waiting: string[] = []
		let frame = 0
		const end = streamDatabaseLogs(db.id, since, true, {
			onLog: (line) => {
				waiting.push(line.replace(/\n$/, ''))
				frame ||= requestAnimationFrame(() => {
					raw = [...raw, ...waiting].slice(-KEEP)
					waiting = []
					frame = 0
				})
			},
			onError: (msg) => (error = msg || 'The connection was lost.')
		})
		stop = () => {
			end()
			cancelAnimationFrame(frame)
		}
	}
	onMount(() => {
		listen()
		return () => stop?.()
	})
	$effect(() => pollVisible(count, 30_000))

	let lines = $derived(databaseLines(parseLines(raw.join('\n'))))
	let shown = $derived(
		level === 'all' ? lines : lines.filter((l) => l.level === 'err')
	)

	const times = (n: number, one: string, many: string) =>
		`${n} ${n === 1 ? one : many}`
	let seconds = $derived((counted?.slow_ms ?? 1000) / 1000)
	let slow = $derived(
		counted?.slow
			? `${times(counted.slow, 'question', 'questions')} took longer than ${times(seconds, 'second', 'seconds')} ${PERIOD[since]}.`
			: ''
	)
	let errors = $derived(
		counted?.errors
			? `${times(counted.errors, 'error', 'errors')} ${PERIOD[since]}.`
			: ''
	)
</script>

{#if slow || errors}
	<Notice
		tone="warn"
		title={slow || errors}
		text={slow
			? `${errors} The yellow lines show what was asked.`.trim()
			: 'The red lines show what went wrong.'}
		class="mt-6"
	/>
{/if}

<div class="mt-4.5 mb-3.5 flex flex-wrap items-center gap-3">
	<Segmented
		bind:value={level}
		label="Lines"
		items={[
			['all', 'Everything'],
			['err', 'Errors']
		]}
	/>
	<FilterMenu
		label="Period"
		bind:value={
			() => since,
			(v) => {
				since = v
				listen()
			}
		}
		items={SINCE}
	/>
	<FindInput bind:value={find} class="min-w-40 flex-1" />
	<FollowSwitch bind:follow />
	<Button
		variant="secondary"
		size="sm"
		onclick={() => log?.download(`${db.name}-log.txt`)}
	>
		<Icon name="download" />
		Download
	</Button>
</div>

{#if error}
	<div class="mb-3.5">
		<Failure text={`The log stopped: ${error}`} onRetry={listen} />
	</div>
{/if}
<LogBox
	bind:this={log}
	bind:follow
	lines={shown}
	{find}
	emptyText={level === 'all'
		? 'No lines in this period. New lines appear here by themselves.'
		: 'No such lines in this period.'}
	class="h-97.5"
/>
