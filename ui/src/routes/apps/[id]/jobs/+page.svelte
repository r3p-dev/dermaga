<script lang="ts">
	import { getContext } from 'svelte'
	import {
		createJob,
		deleteJob,
		listJobRuns,
		listJobs,
		runJobNow,
		updateJob
	} from '#lib/api.js'
	import type {
		AppDetailResponse,
		JobInfo,
		JobRunInfo
	} from '#lib/types/api.js'
	import { Clock, Pencil, Play, Plus, Trash2 } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
		refresh: () => Promise<void>
	}>('appWorkspace')

	let app = $derived(ctx.app)

	let jobs = $state<JobInfo[]>([])
	let serverTZ = $state('UTC')
	let loading = $state(true)
	let error = $state<string | null>(null)
	let actionMsg = $state<string | null>(null)

	let formOpen = $state(false)
	let editing = $state<JobInfo | null>(null)
	let name = $state('')
	let command = $state('')
	let preset = $state('manual')
	let customSchedule = $state('')
	let timeLimitSec = $state('600')
	let saving = $state(false)
	let formError = $state<string | null>(null)

	let openRunsJobId = $state<string | null>(null)
	let runs = $state<JobRunInfo[]>([])
	let runsLoading = $state(false)

	let deleteTarget = $state<JobInfo | null>(null)
	let deleteOpen = $state(false)
	let deleting = $state(false)

	const PRESETS = [
		{ value: 'manual', label: 'Manual (Run now only)' },
		{ value: '*:0/15', label: 'Every 15 minutes (*:0/15)' },
		{ value: 'hourly', label: 'Hourly (hourly)' },
		{ value: 'daily', label: 'Daily (daily)' },
		{ value: 'weekly', label: 'Weekly (weekly)' },
		{ value: 'custom', label: 'Custom systemd calendar' }
	]

	function scheduleLabel(schedule: string): string {
		if (schedule === 'manual') return 'Manual (Run now only)'
		return schedule
	}

	function runTone(status: string): 'ok' | 'warn' | 'err' | undefined {
		if (status === 'succeeded') return 'ok'
		if (status === 'skipped') return 'warn'
		if (status === 'failed' || status === 'timed_out') return 'err'
		return undefined
	}

	async function refreshJobs() {
		if (!app) return
		loading = true
		error = null
		try {
			const res = await listJobs(app.id)
			serverTZ = res.server_time_zone || 'UTC'
			jobs = res.jobs || []
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load jobs'
		} finally {
			loading = false
		}
	}

	$effect(() => {
		if (app?.id) {
			refreshJobs()
		}
	})

	function openCreate() {
		editing = null
		name = ''
		command = ''
		preset = 'manual'
		customSchedule = ''
		timeLimitSec = '600'
		formError = null
		formOpen = true
	}

	function openEdit(j: JobInfo) {
		editing = j
		name = j.name
		command = j.command
		if (
			['manual', '*:0/15', 'hourly', 'daily', 'weekly'].includes(j.schedule)
		) {
			preset = j.schedule
			customSchedule = ''
		} else {
			preset = 'custom'
			customSchedule = j.schedule
		}
		timeLimitSec = String(j.time_limit_sec)
		formError = null
		formOpen = true
	}

	async function handleSave(e: SubmitEvent) {
		e.preventDefault()
		if (!app || saving) return
		saving = true
		formError = null
		actionMsg = null
		const schedule = preset === 'custom' ? customSchedule.trim() : preset
		try {
			const payload = {
				name: name.trim(),
				command: command.trim(),
				schedule,
				time_limit_sec: Number(timeLimitSec) || 600
			}
			if (editing) {
				await updateJob(editing.id, payload)
				actionMsg = `Updated job ${payload.name}.`
			} else {
				await createJob(app.id, payload)
				actionMsg = `Created job ${payload.name}.`
			}
			formOpen = false
			await refreshJobs()
		} catch (err) {
			formError = err instanceof Error ? err.message : 'Failed to save job'
		} finally {
			saving = false
		}
	}

	async function handleRunNow(j: JobInfo) {
		error = null
		actionMsg = null
		try {
			await runJobNow(j.id)
			actionMsg = `Started ${j.name}.`
			openRunsJobId = j.id
			await loadRuns(j.id)
			setTimeout(refreshJobs, 1500)
			setTimeout(() => loadRuns(j.id), 1500)
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to start job'
		}
	}

	async function loadRuns(jobId: string) {
		runsLoading = true
		try {
			runs = await listJobRuns(jobId)
		} catch {
			runs = []
		} finally {
			runsLoading = false
		}
	}

	async function toggleRuns(jobId: string) {
		if (openRunsJobId === jobId) {
			openRunsJobId = null
			return
		}
		openRunsJobId = jobId
		await loadRuns(jobId)
	}

	async function handleDelete() {
		if (!deleteTarget) return
		deleting = true
		error = null
		try {
			await deleteJob(deleteTarget.id)
			if (openRunsJobId === deleteTarget.id) openRunsJobId = null
			deleteOpen = false
			deleteTarget = null
			await refreshJobs()
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to delete job'
		} finally {
			deleting = false
		}
	}
</script>

{#if app}
	<div class="space-y-6">
		<div class="flex flex-wrap items-center justify-between gap-4">
			<div>
				<h2 class="text-sm font-semibold text-foreground">Scheduled jobs</h2>
				<p
					class="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground"
				>
					<Clock class="size-3.5" />
					<span>
						Server time zone:
						<strong class="font-mono text-foreground">{serverTZ}</strong>
						(WIB is UTC+7). Runs missed while the daemon is down are not replayed.
					</span>
				</p>
			</div>
			<Button size="sm" class="gap-1.5" onclick={openCreate}>
				<Plus class="size-3.5" />
				<span>Add job</span>
			</Button>
		</div>

		{#if error}
			<div
				role="alert"
				class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] text-err"
			>
				{error}
			</div>
		{/if}

		{#if actionMsg}
			<div
				class="rounded-xl border border-ok/25 bg-ok-bg px-4 py-3 text-[13px] text-ok"
			>
				{actionMsg}
			</div>
		{/if}

		{#if formOpen}
			<section
				class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
			>
				<h3 class="text-sm font-semibold text-foreground">
					{editing ? `Edit job ${editing.name}` : 'New job'}
				</h3>
				{#if formError}
					<div
						role="alert"
						class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs text-err"
					>
						{formError}
					</div>
				{/if}
				<form class="space-y-4" onsubmit={handleSave}>
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<FormField label="Name" forId="job-name">
							<Input
								id="job-name"
								bind:value={name}
								placeholder="payments-remind"
								required
							/>
						</FormField>
						<FormField label="Time limit (seconds)" forId="job-limit">
							<Input
								id="job-limit"
								type="number"
								min="1"
								max="86400"
								bind:value={timeLimitSec}
								required
							/>
						</FormField>
					</div>
					<FormField label="Command" forId="job-command">
						<Input
							id="job-command"
							bind:value={command}
							placeholder="node ace payments:remind"
							class="font-mono"
							required
						/>
					</FormField>
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<FormField label="Schedule" forId="job-schedule">
							<select
								id="job-schedule"
								bind:value={preset}
								class="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm text-foreground"
							>
								{#each PRESETS as p (p.value)}
									<option value={p.value}>{p.label}</option>
								{/each}
							</select>
						</FormField>
						{#if preset === 'custom'}
							<FormField
								label="Calendar expression"
								forId="job-custom-schedule"
							>
								<Input
									id="job-custom-schedule"
									bind:value={customSchedule}
									placeholder="*-*-* 02:30:00"
									class="font-mono"
									required
								/>
							</FormField>
						{/if}
					</div>
					<p
						class="rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground"
					>
						When a run hits its time limit, dermaga sends SIGTERM to the job's
						process group and SIGKILL 10 s later. A command that calls
						<code class="font-mono text-foreground">setsid()</code> leaves the group
						and is not stopped.
					</p>
					<div class="flex items-center gap-2">
						<Button type="submit" size="sm" disabled={saving}>
							{saving ? 'Saving…' : editing ? 'Save changes' : 'Create job'}
						</Button>
						<Button
							type="button"
							variant="outline"
							size="sm"
							onclick={() => (formOpen = false)}
						>
							Cancel
						</Button>
					</div>
				</form>
			</section>
		{/if}

		<section
			class="rounded-xl border border-border bg-card shadow-(--shadow-panel)"
		>
			{#if loading && jobs.length === 0}
				<p class="p-6 text-[13px] text-muted-foreground">Loading jobs…</p>
			{:else if jobs.length === 0}
				<p class="p-6 text-[13px] text-muted-foreground">
					No jobs yet. Add a scheduled or manual command to run inside the live
					container.
				</p>
			{:else}
				<div class="divide-y divide-border">
					{#each jobs as j (j.id)}
						<div class="space-y-3 p-5">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 space-y-1">
									<div class="flex flex-wrap items-center gap-2">
										<span
											class="font-mono text-sm font-semibold text-foreground"
										>
											{j.name}
										</span>
										<StatusBadge label={scheduleLabel(j.schedule)} />
										{#if j.last_run}
											<StatusBadge
												label={j.last_run.status}
												tone={runTone(j.last_run.status)}
											/>
										{/if}
									</div>
									<div
										class="font-mono text-xs break-all text-muted-foreground"
									>
										{j.command}
									</div>
									{#if j.last_run?.status === 'skipped' && j.last_run.output}
										<p class="text-xs text-warn">
											Skipped: {j.last_run.output}
										</p>
									{/if}
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<Button
										size="sm"
										class="gap-1.5"
										onclick={() => handleRunNow(j)}
									>
										<Play class="size-3.5" />
										<span>Run now</span>
									</Button>
									<Button
										variant="outline"
										size="sm"
										onclick={() => toggleRuns(j.id)}
									>
										{openRunsJobId === j.id ? 'Hide runs' : 'Runs'}
									</Button>
									<Button
										variant="ghost"
										size="icon-sm"
										aria-label={`Edit ${j.name}`}
										onclick={() => openEdit(j)}
									>
										<Pencil class="size-3.5" />
									</Button>
									<Button
										variant="ghost"
										size="icon-sm"
										aria-label={`Delete ${j.name}`}
										onclick={() => {
											deleteTarget = j
											deleteOpen = true
										}}
									>
										<Trash2 class="size-3.5" />
									</Button>
								</div>
							</div>

							{#if openRunsJobId === j.id}
								<div
									class="space-y-2 rounded-lg border border-border bg-muted/20 p-3"
								>
									{#if runsLoading}
										<p class="text-xs text-muted-foreground">Loading runs…</p>
									{:else if runs.length === 0}
										<p class="text-xs text-muted-foreground">No runs yet.</p>
									{:else}
										{#each runs as r (r.id)}
											<div
												class="space-y-1 border-b border-border pb-2 last:border-b-0 last:pb-0"
											>
												<div
													class="flex flex-wrap items-center justify-between gap-2 text-xs"
												>
													<div class="flex flex-wrap items-center gap-2">
														<StatusBadge
															label={r.status}
															tone={runTone(r.status)}
														/>
														<span class="font-mono text-muted-foreground">
															{r.trigger}
														</span>
														{#if r.exit_code !== null && r.exit_code !== undefined}
															<span class="font-mono text-muted-foreground">
																exit {r.exit_code}
															</span>
														{/if}
													</div>
													<span class="font-mono text-muted-foreground">
														{r.started_at}
													</span>
												</div>
												{#if r.output}
													<pre
														class="overflow-x-auto rounded bg-background p-2 font-mono text-xs text-foreground">{r.output}</pre>
												{/if}
											</div>
										{/each}
									{/if}
								</div>
							{/if}
						</div>
					{/each}
				</div>
			{/if}
		</section>
	</div>

	<ConfirmDialog
		bind:open={deleteOpen}
		title={`Delete job ${deleteTarget?.name ?? ''}?`}
		description="Its systemd timer and run history will be removed."
		confirmLabel="Delete job"
		loading={deleting}
		onConfirm={handleDelete}
	/>
{/if}
