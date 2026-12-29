<script lang="ts">
	import { untrack } from 'svelte'
	import { page } from '$app/state'
	import { listDeployments } from '#lib/api.js'
	import { appHealth } from '#lib/home.js'
	import { shell } from '#lib/shell.svelte.js'
	import { fullDate } from '#lib/time.js'
	import { versionBadge, versionCode, versionName } from '#lib/versions.js'
	import type {
		GlobalDeploymentItem,
		GlobalDeploymentsResponse
	} from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FilterMenu from '#lib/components/molecules/FilterMenu.svelte'
	import FindInput from '#lib/components/molecules/FindInput.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	const LIMIT = 7
	let q = $state('')
	let asked = $state('')
	let project = $state(page.url.searchParams.get('project') ?? '')
	let result = $state<'' | 'online' | 'failed' | 'skipped'>('')
	let period = $state<'7d' | '30d' | 'all'>('7d')
	let offset = $state(0)
	let list = $state<GlobalDeploymentsResponse | null>(null)
	let error = $state<string | null>(null)

	let turn = 0
	async function load() {
		const mine = ++turn
		try {
			const next = await listDeployments(LIMIT, offset, {
				project,
				result,
				period,
				q: asked
			})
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
		void [asked, project, result, period, offset]
		untrack(load)
	})
	let busy = $derived((list?.working ?? 0) + (list?.waiting ?? 0) > 0)
	$effect(() => {
		const timer = setInterval(load, busy ? 5_000 : 30_000)
		return () => clearInterval(timer)
	})

	const first =
		<T extends string>(set: (v: T) => void) =>
		(v: T) => {
			set(v)
			offset = 0
		}

	const WHY: [start: string, text: string][] = [
		['the app deploys from', 'Pushed to another branch'],
		['the branch was deleted', 'The branch was deleted'],
		['the app is stopped', 'The app is stopped'],
		['deploy on push is off', 'Updating by itself is off'],
		['no changed file', 'No watched file changed']
	]
	function below(d: GlobalDeploymentItem): string {
		if (d.status !== 'skipped') return versionCode(d)
		const reason = d.error_message ?? ''
		return WHY.find(([start]) => reason.startsWith(start))?.[1] ?? reason
	}
	const nameOf = (d: GlobalDeploymentItem) =>
		d.release_number === 0 && !d.commit_message ? 'A push' : versionName(d)
	const isDown = (d: GlobalDeploymentItem) => {
		const app = shell.apps.find((a) => a.id === d.app_id)
		return app ? ['stopped', 'off'].includes(appHealth(app)) : false
	}
	let filtered = $derived(
		Boolean(asked || project || result) || period !== 'all'
	)
	let building = $derived.by(() => {
		if (!list) return ''
		const { working, waiting } = list
		return `${working} ${working === 1 ? 'is' : 'are'} being built, ${waiting === 0 ? 'none are' : waiting === 1 ? '1 is' : `${waiting} are`} waiting.`
	})
</script>

<svelte:head><title>Deployments &bull; dermaga</title></svelte:head>

<PageHeader
	title="Deployments"
	subtitle="Every new version of every app on this server."
/>

<div class="mt-6.5 flex flex-wrap items-center gap-3">
	<FindInput
		bind:value={q}
		label="Search a change or an app"
		class="w-full sm:w-70"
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
		label="Result"
		bind:value={() => result, first((v) => (result = v))}
		items={[
			['', 'Any result'],
			['online', 'Online'],
			['failed', 'Failed'],
			['skipped', 'Skipped']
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

{#if busy}
	<Notice
		icon="clock"
		title={building}
		text="dermaga builds one app at a time, so your websites stay fast."
		class="mt-5"
	/>
{/if}

<div class="mt-3.5">
	{#if error}
		<Failure text={error} onRetry={load} />
	{:else if !list}
		<div role="status">
			<span class="sr-only">Loading…</span>
			<Skeleton class="h-96 rounded-xl" />
		</div>
	{:else if list.total === 0}
		<EmptyState
			title={filtered ? 'Nothing matches' : 'No deployments yet'}
			description={filtered
				? 'Try another word, project, result or period.'
				: 'The first one appears when you put an app online.'}
		/>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>App</Table.Head>
					<Table.Head>Change</Table.Head>
					<Table.Head class="max-sm:hidden">Started</Table.Head>
					<Table.Head class="max-sm:hidden">
						<span class="sr-only">Result</span>
					</Table.Head>
					<Table.Head class="pr-0">
						<span class="sr-only">Log</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each list.deployments as d (d.id || d.app_id + d.started_at)}
					{@const badge = versionBadge(d.status, isDown(d))}
					<Table.Row>
						<Table.Cell>
							<a
								href={`/apps/${d.app_id}`}
								class="touch-area font-semibold wrap-anywhere hover:underline"
							>
								{d.app_name}
							</a>
							<div>
								<span class="text-sm wrap-anywhere text-muted-foreground">
									in {d.project_name}
								</span>
							</div>
						</Table.Cell>
						<Table.Cell>
							<b class="font-semibold wrap-anywhere">{nameOf(d)}</b>
							<div>
								<span class="text-sm text-muted-foreground">{below(d)}</span>
							</div>
							<div class="mt-1 text-sm text-muted-foreground sm:hidden">
								{fullDate(new Date(d.started_at))}
								{#if badge}
									<StatusBadge
										{...badge}
										dot={badge.label !== 'Skipped'}
										class="mt-1.5"
									/>
								{/if}
							</div>
						</Table.Cell>
						<Table.Cell class="whitespace-nowrap max-sm:hidden">
							{fullDate(new Date(d.started_at))}
						</Table.Cell>
						<Table.Cell class="max-sm:hidden">
							{#if badge}
								<StatusBadge {...badge} dot={badge.label !== 'Skipped'} />
							{/if}
						</Table.Cell>
						<Table.Cell class="pr-0 text-right">
							{#if d.id}
								<a
									href={`/deployments/${d.id}`}
									aria-label={`Open log: ${nameOf(d)}`}
									class="touch-area font-semibold whitespace-nowrap text-accent-text hover:underline max-sm:py-2.5"
								>
									<span class="max-sm:hidden">Open log</span>
									<span class="sm:hidden">Log</span>
								</a>
							{/if}
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<TablePagination
			total={list.total}
			limit={LIMIT}
			{offset}
			noun={['deployment', 'deployments']}
			onPageChange={(o) => (offset = o)}
		/>
	{/if}
</div>
