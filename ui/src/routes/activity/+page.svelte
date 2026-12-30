<script lang="ts">
	import { untrack } from 'svelte'
	import { activityFile, getActivity, type ActivityFilter } from '#lib/api.js'
	import { ICONS, type IconName } from '#lib/icons.js'
	import { shell } from '#lib/shell.svelte.js'
	import { fullDate } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { AuditLogEntry, AuditLogsResponse } from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FilterMenu from '#lib/components/molecules/FilterMenu.svelte'
	import FindInput from '#lib/components/molecules/FindInput.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	const LIMIT = 8
	const DAYS = { '7d': 7, '30d': 30, all: 0 }
	let q = $state('')
	let asked = $state('')
	let who = $state<'' | 'you' | 'github' | 'dermaga'>('')
	let project = $state('')
	let period = $state<keyof typeof DAYS>('7d')
	let offset = $state(0)
	let list = $state<AuditLogsResponse | null>(null)
	let error = $state<string | null>(null)

	const filter = (): ActivityFilter => ({
		who,
		project_id: project,
		q: asked,
		since: DAYS[period]
			? new Date(Date.now() - DAYS[period] * 86_400_000)
					.toISOString()
					.replace(/\.\d+/, '')
			: ''
	})

	let turn = 0
	async function load() {
		const mine = ++turn
		try {
			const next = await getActivity(LIMIT, offset, filter())
			if (mine !== turn) return
			list = next
			error = null
		} catch (err) {
			if (mine === turn)
				error = err instanceof Error ? err.message : 'The list did not load.'
		}
	}

	// The search waits until the typing stops.
	$effect(() => {
		const next = q.trim()
		if (next === untrack(() => asked)) return
		const timer = setTimeout(() => {
			asked = next
			offset = 0
		}, 300)
		return () => clearTimeout(timer)
	})
	$effect(() => {
		void [asked, who, project, period, offset]
		untrack(load)
	})

	const first =
		<T extends string>(set: (v: T) => void) =>
		(v: T) => {
			set(v)
			offset = 0
		}
	let filtered = $derived(Boolean(asked || who || project) || period !== 'all')
	const TONE: Record<string, string> = {
		alert: 'bg-err-bg text-err',
		lock: 'bg-ok-bg text-ok',
		server: 'bg-ok-bg text-ok'
	}
	const iconOf = (e: AuditLogEntry): IconName =>
		e.icon in ICONS ? (e.icon as IconName) : 'activity'

	function download() {
		location.assign(activityFile(filter()))
		const most = list?.file_limit ?? 0
		pushToast(
			list && list.total > most
				? `Preparing the file with the newest ${most.toLocaleString('en-US')} rows`
				: 'Preparing the file',
			'ok'
		)
	}
</script>

<svelte:head><title>Activity &bull; dermaga</title></svelte:head>

<PageHeader title="Activity" subtitle="Who did what on this server.">
	{#snippet actions()}
		<Button
			variant="secondary"
			disabled={!list || list.total === 0}
			onclick={download}
		>
			<Icon name="download" class="size-4.5" />
			Download as a table
		</Button>
	{/snippet}
</PageHeader>

<div class="mt-6.5 mb-2.5 flex flex-wrap items-center gap-3">
	<FindInput bind:value={q} label="Search activity" class="w-full sm:w-70" />
	<FilterMenu
		label="Who"
		bind:value={() => who, first((v) => (who = v))}
		items={[
			['', 'Everyone'],
			['you', 'You'],
			['github', 'GitHub'],
			['dermaga', 'dermaga itself']
		]}
	/>
	<FilterMenu
		label="Project"
		bind:value={() => project, first((v) => (project = v))}
		items={[
			['', 'All projects'],
			...shell.projects.map((p) => [p.id, p.name] as const)
		]}
	/>
	<FilterMenu
		label="Period"
		bind:value={() => period, first((v) => (period = v))}
		items={[
			['7d', 'Last 7 days'],
			['30d', 'Last 30 days'],
			['all', 'All time']
		]}
	/>
</div>

{#if error}
	<Failure text={error} onRetry={load} />
{:else if !list}
	<div role="status">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else if list.total === 0}
	<EmptyState
		title={filtered ? 'Nothing matches' : 'Nothing happened yet'}
		description={filtered
			? 'Try another word, person, project or period.'
			: 'Everything that you, GitHub or dermaga does appears here.'}
	/>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head class="sm:w-[66.9%]">What happened</Table.Head>
				<Table.Head class="w-[15.1%] max-sm:hidden">Where</Table.Head>
				<Table.Head class="max-sm:hidden">When</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each list.logs as e (e.id)}
				{@const when = fullDate(new Date(e.created_at))}
				<Table.Row>
					<Table.Cell>
						<div class="flex items-center gap-3.5">
							<span
								class={[
									'grid size-10 shrink-0 place-items-center rounded-[12px]',
									TONE[iconOf(e)] ?? 'bg-accent-soft text-accent-text'
								]}
							>
								<Icon name={iconOf(e)} stroke={2} class="size-5" />
							</span>
							<div class="min-w-0">
								<b class="font-semibold wrap-anywhere">{e.title}</b>
								<div class="wrap-anywhere text-muted-foreground">
									<span class="text-sm">{e.note}</span>
								</div>
								<div
									class="text-sm wrap-anywhere text-muted-foreground sm:hidden"
								>
									{e.where}, {when}
								</div>
							</div>
						</div>
					</Table.Cell>
					<Table.Cell class="wrap-anywhere max-sm:hidden">{e.where}</Table.Cell>
					<Table.Cell class="whitespace-nowrap max-sm:hidden">
						{when}
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={list.total}
		limit={LIMIT}
		{offset}
		noun={['event', 'events']}
		onPageChange={(o) => (offset = o)}
	/>
{/if}
