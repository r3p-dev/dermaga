<script lang="ts">
	import { onMount } from 'svelte'
	import { streamRuntimeLogs } from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { parseLines } from '#lib/logs.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FilterMenu from '#lib/components/molecules/FilterMenu.svelte'
	import FindInput from '#lib/components/molecules/FindInput.svelte'
	import FollowSwitch from '#lib/components/molecules/FollowSwitch.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import LogBox from '#lib/components/organisms/LogBox.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	// The page keeps this many lines, so a busy app does not fill the browser.
	const KEEP = 5000

	type Since = '15m' | '1h' | 'today'
	const SINCE = [
		['15m', 'Last 15 minutes'],
		['1h', 'Last hour'],
		['today', 'Today']
	] as const

	let since = $state<Since>('15m')
	let level = $state<'all' | 'warn' | 'err'>('all')
	let find = $state('')
	let follow = $state(true)
	let raw = $state.raw<string[]>([])
	let error = $state<string | null>(null)
	let log = $state<LogBox | null>(null)

	let stop: (() => void) | undefined
	function listen() {
		stop?.()
		raw = []
		error = null
		// Lines come one event at a time: show them together, once per frame.
		let waiting: string[] = []
		let frame = 0
		const end = streamRuntimeLogs(app.id, since, true, {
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

	let lines = $derived(parseLines(raw.join('\n')))
	let shown = $derived(
		level === 'all' ? lines : lines.filter((l) => l.level === level)
	)
	// The stack under an error is part of it, not a second one.
	let errors = $derived(
		lines.filter((l) => l.level === 'err' && !/^\s*at /.test(l.text))
	)
	let period = $derived(
		since === 'today'
			? 'today'
			: `in the ${since === '15m' ? 'last 15 minutes' : 'last hour'}`
	)
</script>

{#if errors.length > 0}
	<Notice
		tone="err"
		title={`${errors.length} ${errors.length === 1 ? 'error' : 'errors'} ${period}.`}
		text={`The last one: ${errors.at(-1)!.text}`}
		class="mt-6"
	>
		<Button variant="plain" size="sm" onclick={() => (level = 'err')}>
			Show only errors
		</Button>
	</Notice>
{/if}

<div class="mt-4.5 mb-3.5 flex flex-wrap items-center gap-3">
	<Segmented
		bind:value={level}
		label="Lines"
		items={[
			['all', 'Everything'],
			['warn', 'Warnings'],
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
		onclick={() => log?.download(`${app.name}-log.txt`)}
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
	class="h-100"
/>
