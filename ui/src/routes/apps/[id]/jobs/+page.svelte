<script lang="ts">
	import { untrack } from 'svelte'
	import { deleteJob, listJobRuns, listJobs, runJobNow } from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { scheduleWords } from '#lib/schedule.js'
	import { dayAndTime, fullDate, serverClock } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { JobInfo, JobRunInfo, JobRunsResponse } from '#lib/types/api.js'
	import { duration } from '#lib/versions.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import TaskDialog from '#lib/components/organisms/TaskDialog.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	const LIMIT = 3
	let tasks = $state<JobInfo[] | null>(null)
	let zone = $state('UTC')
	let error = $state<string | null>(null)
	let chosenId = $state('')
	let chosen = $derived(tasks?.find((t) => t.id === chosenId) ?? tasks?.[0])
	let runs = $state<JobRunsResponse | null>(null)
	let offset = $state(0)
	let heading = $state<HTMLElement | null>(null)

	let formOpen = $state(false)
	let editing = $state<JobInfo | null>(null)
	let deleteOpen = $state(false)
	let busy = $state(false)
	let actionError = $state<string | null>(null)
	let output = $state<JobRunInfo | null>(null)
	let outputOpen = $state(false)

	async function load() {
		try {
			const res = await listJobs(app.id)
			tasks = res.jobs ?? []
			zone = res.server_time_zone || 'UTC'
			error = null
		} catch (err) {
			error = err instanceof Error ? err.message : 'The tasks did not load.'
		}
		await loadRuns()
	}
	async function loadRuns() {
		const [id, from] = [chosen?.id, offset]
		if (!id) {
			runs = null
			return
		}
		try {
			const res = await listJobRuns(id, LIMIT, from)
			if (id === chosen?.id && from === offset) runs = res
		} catch (err) {
			error = err instanceof Error ? err.message : 'The history did not load.'
		}
	}
	let running = $derived(
		tasks?.some((t) => t.last_run?.status === 'running') ?? false
	)
	$effect(() => {
		untrack(load)
	})
	$effect(() => {
		const timer = setInterval(load, running ? 2_000 : 30_000)
		return () => clearInterval(timer)
	})

	// Everything here is told in the time of the server, which is when tasks run.
	const wall = (iso: string) => serverClock(iso, zone)
	const when = (iso: string) =>
		dayAndTime(wall(iso), new Date(serverClock(Date.now(), zone)))

	const RESULT: Record<string, [string, 'ok' | 'warn' | 'err' | 'muted']> = {
		running: ['Running', 'warn'],
		succeeded: ['Done', 'ok'],
		failed: ['Failed', 'err'],
		timed_out: ['Took too long', 'err'],
		skipped: ['Skipped', 'muted']
	}
	const badge = (status: string) => {
		const [label, tone] = RESULT[status] ?? [status, 'muted']
		return { label, tone }
	}

	async function runNow(t: JobInfo) {
		try {
			await runJobNow(t.id)
			pushToast(`“${t.name}” started`, 'ok')
			chosenId = t.id
			offset = 0
			await load()
		} catch (err) {
			pushToast(
				`Not started: ${err instanceof Error ? err.message : 'no answer from the server'}`,
				'err'
			)
		}
	}

	async function remove() {
		if (!chosen) return
		busy = true
		actionError = null
		try {
			await deleteJob(chosen.id)
			deleteOpen = false
			chosenId = ''
			offset = 0
			await load()
		} catch (err) {
			actionError = err instanceof Error ? err.message : 'Nothing was deleted.'
		} finally {
			busy = false
		}
	}
</script>

<SectionHead title="Tasks that run by themselves">
	<Button
		size="sm"
		onclick={() => {
			editing = null
			formOpen = true
		}}
	>
		<Icon name="plus" />
		Add task
	</Button>
</SectionHead>

{#if error}
	<Failure text={error} onRetry={load} />
{:else if !tasks}
	<div role="status">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-52 rounded-xl" />
	</div>
{:else if tasks.length === 0}
	<EmptyState
		title="No tasks yet"
		description="Add one for work that repeats, such as sending reminders every morning."
	/>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Task</Table.Head>
				<Table.Head class="max-md:hidden">How often</Table.Head>
				<Table.Head class="max-md:hidden">Last run</Table.Head>
				<Table.Head class="max-md:hidden">Next run</Table.Head>
				<Table.Head class="pr-0">
					<span class="sr-only">Actions</span>
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each tasks as t (t.id)}
				<Table.Row>
					<Table.Cell>
						<b class="font-semibold wrap-anywhere">{t.name}</b>
						<div class="font-mono text-xs wrap-anywhere text-muted-foreground">
							{t.command}
						</div>
						<div class="mt-1 text-sm text-muted-foreground md:hidden">
							{scheduleWords(t.schedule)}
							{#if t.last_run}
								<span class="mt-1 flex flex-wrap items-center gap-2">
									<StatusBadge {...badge(t.last_run.status)} />
									{when(t.last_run.started_at)}
								</span>
							{/if}
							{#if t.next_run_at}
								<span class="mt-1 block">Next: {when(t.next_run_at)}</span>
							{/if}
						</div>
					</Table.Cell>
					<Table.Cell class="max-md:hidden">
						{scheduleWords(t.schedule)}
					</Table.Cell>
					<Table.Cell class="max-md:hidden">
						{#if t.last_run}
							<div class="flex flex-wrap items-center gap-2.5">
								<StatusBadge {...badge(t.last_run.status)} />
								<span class="text-sm text-muted-foreground">
									{when(t.last_run.started_at)}
								</span>
							</div>
						{:else}
							<span class="text-muted-foreground">Never</span>
						{/if}
					</Table.Cell>
					<Table.Cell class="max-md:hidden">
						{t.next_run_at ? when(t.next_run_at) : 'Only by hand'}
					</Table.Cell>
					<Table.Cell class="pr-0">
						<div class="flex items-center justify-end gap-3 max-sm:flex-col">
							<Button
								variant="secondary"
								size="sm"
								aria-label={`Run now: ${t.name}`}
								onclick={() => runNow(t)}
							>
								Run now
							</Button>
							<Button
								variant="link"
								size="sm"
								aria-label={`History of ${t.name}`}
								onclick={() => {
									chosenId = t.id
									offset = 0
									loadRuns()
									heading?.scrollIntoView({ block: 'nearest' })
								}}
							>
								History
							</Button>
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={tasks.length}
		limit={tasks.length}
		offset={0}
		noun={['task', 'tasks']}
		onPageChange={() => {}}
	/>

	{#if chosen}
		<div bind:this={heading}>
			<SectionHead title={`History of “${chosen.name}”`} class="mt-7.5">
				<div class="-my-1 flex items-center gap-1">
					<Button
						variant="link"
						size="sm"
						aria-label={`Change task ${chosen.name}`}
						onclick={() => {
							editing = chosen!
							formOpen = true
						}}
					>
						Change task
					</Button>
					<Button
						variant="link"
						size="sm"
						class="text-err"
						aria-label={`Delete task ${chosen.name}`}
						onclick={() => {
							actionError = null
							deleteOpen = true
						}}
					>
						Delete task
					</Button>
				</div>
			</SectionHead>
		</div>
		{#if !runs}
			<Skeleton class="h-52 rounded-xl" />
		{:else if runs.total === 0}
			<EmptyState
				title="It has not run yet"
				description="Press “Run now” to try it."
			/>
		{:else}
			<Table.Root>
				<Table.Header>
					<Table.Row>
						<Table.Head class="sm:w-[39%]">Started</Table.Head>
						<Table.Head class="w-[22%] max-sm:hidden">Started by</Table.Head>
						<Table.Head class="w-[21%] max-sm:hidden">Took</Table.Head>
						<Table.Head>Result</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each runs.runs as r (r.id)}
						{@const by = r.trigger === 'schedule' ? 'Schedule' : 'admin'}
						{@const took =
							r.finished_at && r.status !== 'skipped'
								? duration(r.started_at, r.finished_at)
								: ''}
						<Table.Row>
							<Table.Cell>
								<button
									type="button"
									class="rounded-sm text-left hover:underline max-sm:min-h-11"
									title="See what it said"
									onclick={() => {
										output = r
										outputOpen = true
									}}
								>
									{fullDate(new Date(wall(r.started_at)))}
								</button>
								<span class="block text-sm text-muted-foreground sm:hidden">
									{[by, took].filter(Boolean).join(', ')}
								</span>
							</Table.Cell>
							<Table.Cell class="max-sm:hidden">{by}</Table.Cell>
							<Table.Cell class="max-sm:hidden">{took}</Table.Cell>
							<Table.Cell>
								<StatusBadge {...badge(r.status)} />
								{#if !['running', 'succeeded'].includes(r.status)}
									<Button
										variant="link"
										size="sm"
										aria-label={`See why, ${fullDate(new Date(wall(r.started_at)))}`}
										onclick={() => {
											output = r
											outputOpen = true
										}}
									>
										See why
									</Button>
								{/if}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
			<TablePagination
				total={runs.total}
				limit={LIMIT}
				{offset}
				noun={['run', 'runs']}
				onPageChange={(o) => {
					offset = o
					loadRuns()
				}}
			/>
		{/if}
	{/if}
{/if}
<p class="mt-4.5 text-muted-foreground">
	A task never runs twice at the same time. It is skipped while your app is
	updating or stopped.
</p>

<TaskDialog
	bind:open={formOpen}
	appId={app.id}
	{zone}
	task={editing}
	onSaved={(t) => {
		pushToast(editing ? 'Task saved' : 'Task added', 'ok')
		chosenId = t.id
		offset = 0
		load()
	}}
/>
<ConfirmDialog
	bind:open={deleteOpen}
	title={`Delete “${chosen?.name ?? ''}”?`}
	description="It does not run again, and its history is deleted."
	confirmLabel="Delete"
	destructive
	loading={busy}
	error={actionError}
	onConfirm={remove}
/>
<Dialog.Root bind:open={outputOpen}>
	<Dialog.Content class="sm:max-w-155">
		<Dialog.Header>
			<Dialog.Title>What the task said</Dialog.Title>
			<Dialog.Description>
				{#if output}
					{badge(output.status).label}, {fullDate(
						new Date(wall(output.started_at))
					)}{output.exit_code === undefined || output.exit_code === null
						? '.'
						: `. It ended with code ${output.exit_code}.`}
				{/if}
			</Dialog.Description>
		</Dialog.Header>
		<!-- A keyboard needs the focus to scroll it. -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<pre
			tabindex="0"
			class="max-h-80 overflow-auto rounded-[16px] bg-log-bg px-5.5 py-4.5 font-mono text-xs whitespace-pre-wrap text-log-fg">{output?.output ||
				'It said nothing.'}</pre>
		<Dialog.Footer>
			<Button variant="secondary" onclick={() => (outputOpen = false)}>
				Close
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
