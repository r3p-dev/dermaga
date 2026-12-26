<script lang="ts">
	import { page } from '$app/state'
	import { databaseWorkspace, formatBytes } from '#lib/database.js'
	import {
		backupDownloadUrl,
		createBackupDestination,
		deleteBackupDestination,
		getDatabaseBackups,
		restoreFromBackup,
		runBackupNow,
		saveBackupSchedule,
		testBackupDestination,
		updateLocalKeepDays,
		type BackupDestinationView,
		type BackupRun,
		type BackupTarget,
		type DatabaseBackupsResponse
	} from '#lib/backups.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import {
		Download,
		HardDrive,
		Play,
		Plus,
		RotateCcw,
		Trash2,
		Cloud,
		CheckCircle2,
		AlertTriangle
	} from '@lucide/svelte'

	const ctx = databaseWorkspace()
	let dbId = $derived(page.params.id ?? '')
	let dbName = $derived(ctx.detail?.database.name ?? '')

	let data = $state<DatabaseBackupsResponse | null>(null)
	let loadError = $state<string | null>(null)
	let notice = $state<string | null>(null)
	let actionError = $state<string | null>(null)

	// Schedule form state
	let enabled = $state(false)
	let scheduleKind = $state<'daily' | 'interval'>('daily')
	let dailyTime = $state('03:00')
	let intervalHours = $state(6)
	let keepCount = $state(7)
	let selectedDestIds = $state<string[]>([])
	let scheduleLoaded = $state(false)
	let savingSchedule = $state(false)
	let runningNow = $state(false)

	// Pagination
	const pageSize = 10
	let offset = $state(0)

	// Local retention editing
	let localKeepDays = $state(3)
	let savingLocal = $state(false)

	// Add S3 destination form
	let showAddDest = $state(false)
	let destName = $state('')
	let destEndpoint = $state('')
	let destRegion = $state('auto')
	let destBucket = $state('')
	let destPrefix = $state('dermaga')
	let destAccessKey = $state('')
	let destSecretKey = $state('')
	let destSSE = $state(true)
	let addingDest = $state(false)

	// Testing destination state
	let testingId = $state<string | null>(null)

	// Restore dialog state
	let restoreTarget = $state<{ run: BackupRun; target: BackupTarget } | null>(
		null
	)
	let restoreConfirm = $state('')
	let restoreClean = $state(true)
	let restoring = $state(false)

	let onlyLocalSelected = $derived(
		selectedDestIds.length > 0 &&
			(data?.destinations ?? [])
				.filter((d) => selectedDestIds.includes(d.id))
				.every((d) => d.kind === 'local')
	)

	let latestFailed = $derived(
		data?.runs.find((r) => r.status === 'failed') ?? null
	)

	function syncScheduleForm(next: DatabaseBackupsResponse) {
		if (scheduleLoaded) return
		enabled = next.schedule.enabled
		scheduleKind = next.schedule.schedule_kind
		dailyTime = next.schedule.daily_time || '03:00'
		intervalHours = next.schedule.interval_hours || 6
		keepCount = next.schedule.keep_count || 7
		selectedDestIds = [...(next.schedule.destination_ids ?? [])]
		const local = next.destinations.find((d) => d.kind === 'local')
		if (local) localKeepDays = local.local_keep_days || 3
		scheduleLoaded = true
	}

	async function load() {
		if (!dbId) return
		try {
			const next = await getDatabaseBackups(dbId, pageSize, offset)
			data = next
			syncScheduleForm(next)
			loadError = null
		} catch (err) {
			loadError = err instanceof Error ? err.message : 'Failed to load backups'
		}
	}

	$effect(() => {
		if (!dbId) return
		scheduleLoaded = false
		load()
		const timer = setInterval(load, 4000)
		return () => clearInterval(timer)
	})

	function toggleDest(id: string) {
		if (selectedDestIds.includes(id)) {
			selectedDestIds = selectedDestIds.filter((x) => x !== id)
		} else {
			selectedDestIds = [...selectedDestIds, id]
		}
	}

	async function onSaveSchedule() {
		savingSchedule = true
		actionError = null
		notice = null
		try {
			await saveBackupSchedule(dbId, {
				enabled,
				schedule_kind: scheduleKind,
				daily_time: dailyTime,
				interval_hours: Number(intervalHours),
				keep_count: Number(keepCount),
				destination_ids: selectedDestIds
			})
			notice = enabled
				? 'Scheduled backups saved and enabled.'
				: 'Scheduled backups disabled.'
			scheduleLoaded = false
			await load()
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : 'Failed to save schedule'
		} finally {
			savingSchedule = false
		}
	}

	async function onRunNow() {
		runningNow = true
		actionError = null
		notice = null
		try {
			await runBackupNow(dbId)
			notice = 'Backup started in the background.'
			await load()
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : 'Failed to start backup'
		} finally {
			runningNow = false
		}
	}

	async function onSaveLocalDays(dest: BackupDestinationView) {
		savingLocal = true
		actionError = null
		notice = null
		try {
			await updateLocalKeepDays(dest.id, Number(localKeepDays))
			notice = `Local backups kept for ${localKeepDays} day(s).`
			await load()
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : 'Failed to update retention'
		} finally {
			savingLocal = false
		}
	}

	async function onAddDest() {
		addingDest = true
		actionError = null
		notice = null
		try {
			const created = await createBackupDestination({
				name: destName.trim(),
				endpoint: destEndpoint.trim(),
				region: destRegion.trim() || 'us-east-1',
				bucket: destBucket.trim(),
				prefix: destPrefix.trim(),
				access_key: destAccessKey.trim(),
				secret_key: destSecretKey,
				request_sse: destSSE
			})
			if (!selectedDestIds.includes(created.id)) {
				selectedDestIds = [...selectedDestIds, created.id]
			}
			destName = ''
			destEndpoint = ''
			destBucket = ''
			destAccessKey = ''
			destSecretKey = ''
			showAddDest = false
			notice = `Added destination "${created.name}".`
			await load()
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : 'Failed to add destination'
		} finally {
			addingDest = false
		}
	}

	async function onTestDest(dest: BackupDestinationView) {
		testingId = dest.id
		actionError = null
		notice = null
		try {
			const res = await testBackupDestination(dest.id)
			if (res.public_warning) {
				actionError = res.warning_message || 'Warning: bucket appears public.'
			} else {
				notice = `Connection to "${dest.name}" succeeded.`
			}
			await load()
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : 'Connection test failed'
			await load()
		} finally {
			testingId = null
		}
	}

	async function onDeleteDest(dest: BackupDestinationView) {
		actionError = null
		notice = null
		try {
			await deleteBackupDestination(dest.id)
			selectedDestIds = selectedDestIds.filter((x) => x !== dest.id)
			notice = `Deleted destination "${dest.name}".`
			await load()
		} catch (err) {
			actionError =
				err instanceof Error ? err.message : 'Failed to delete destination'
		}
	}

	async function onConfirmRestore() {
		if (!restoreTarget) return
		restoring = true
		actionError = null
		notice = null
		try {
			await restoreFromBackup(
				dbId,
				restoreTarget.run.id,
				restoreTarget.target.id,
				restoreConfirm.trim(),
				restoreClean
			)
			notice = `Restored ${restoreTarget.run.file_name} into ${dbName}.`
			restoreTarget = null
			restoreConfirm = ''
			await load()
			await ctx.refresh()
		} catch (err) {
			actionError = err instanceof Error ? err.message : 'Restore failed'
		} finally {
			restoring = false
		}
	}

	function formatTime(iso?: string): string {
		if (!iso) return '—'
		const d = new Date(iso)
		if (Number.isNaN(d.getTime())) return iso
		return d.toLocaleString()
	}

	function formatDuration(start?: string, end?: string): string {
		if (!start || !end) return '—'
		const ms = new Date(end).getTime() - new Date(start).getTime()
		if (Number.isNaN(ms) || ms < 0) return '—'
		if (ms < 1000) return `${ms} ms`
		const s = Math.round(ms / 1000)
		if (s < 60) return `${s} s`
		return `${Math.floor(s / 60)}m ${s % 60}s`
	}

	function firstLiveTarget(run: BackupRun): BackupTarget | null {
		return (
			run.targets.find((t) => t.status === 'succeeded') ??
			run.targets[0] ??
			null
		)
	}
</script>

<div class="space-y-6">
	{#if notice}
		<div
			role="status"
			class="rounded-xl border border-ok/30 bg-ok-bg px-4 py-3 text-[13px] text-ok"
		>
			{notice}
		</div>
	{/if}
	{#if actionError}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] wrap-anywhere text-err"
		>
			{actionError}
		</div>
	{/if}
	{#if loadError}
		<div
			role="alert"
			class="rounded-xl border border-err/25 bg-err-bg px-4 py-3 text-[13px] wrap-anywhere text-err"
		>
			{loadError}
		</div>
	{/if}

	{#if latestFailed && latestFailed.id === data?.runs[0]?.id}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-err/30 bg-err-bg px-4 py-3 text-[13px] text-err"
		>
			<div class="flex min-w-0 items-start gap-2">
				<AlertTriangle class="mt-0.5 size-4 shrink-0" />
				<div class="wrap-anywhere">
					<strong>Last backup failed:</strong>
					{latestFailed.error_message || 'Unknown error'}
				</div>
			</div>
			<Button
				variant="outline"
				size="sm"
				disabled={runningNow}
				onclick={onRunNow}
			>
				<Play class="size-3.5" />
				<span>Retry</span>
			</Button>
		</div>
	{/if}

	<!-- Scheduled backups card -->
	<section
		class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
	>
		<div class="mb-4 flex flex-wrap items-center justify-between gap-3">
			<div>
				<h2 class="text-sm font-semibold text-foreground">Scheduled backups</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					pg_dump in custom format while the database keeps running. Roles and
					cluster-wide objects are not included; restore goes into a
					dermaga-managed database.
				</p>
			</div>
			<Button
				size="sm"
				class="h-[34px] gap-1.5 text-[13px]"
				disabled={runningNow}
				onclick={onRunNow}
			>
				<Play class="size-3.5" />
				<span>{runningNow ? 'Starting…' : 'Back up now'}</span>
			</Button>
		</div>

		<div class="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
			<label class="flex items-center gap-2 text-[13px] text-foreground">
				<input type="checkbox" bind:checked={enabled} class="size-4 rounded" />
				<span>Back up {dbName || 'database'} automatically</span>
			</label>

			<div class="space-y-1">
				<label
					for="sched-kind"
					class="text-xs font-medium text-muted-foreground"
				>
					Schedule
				</label>
				<select
					id="sched-kind"
					bind:value={scheduleKind}
					class="h-9 w-full rounded-md border border-border bg-background px-2.5 text-[13px] text-foreground"
				>
					<option value="daily">Daily at a time</option>
					<option value="interval">Every N hours</option>
				</select>
			</div>

			{#if scheduleKind === 'daily'}
				<div class="space-y-1">
					<label
						for="daily-time"
						class="text-xs font-medium text-muted-foreground"
					>
						Time (server timezone)
					</label>
					<Input id="daily-time" type="time" bind:value={dailyTime} />
				</div>
			{:else}
				<div class="space-y-1">
					<label
						for="interval-hours"
						class="text-xs font-medium text-muted-foreground"
					>
						Every (hours, 1–24)
					</label>
					<Input
						id="interval-hours"
						type="number"
						min="1"
						max="24"
						bind:value={intervalHours}
					/>
				</div>
			{/if}

			<div class="space-y-1">
				<label
					for="keep-count"
					class="text-xs font-medium text-muted-foreground"
				>
					S3 copies to keep (Keep)
				</label>
				<Input
					id="keep-count"
					type="number"
					min="1"
					max="365"
					bind:value={keepCount}
				/>
			</div>
		</div>

		{#if onlyLocalSelected}
			<div
				role="note"
				class="mt-4 flex items-start gap-2 rounded-xl border border-warn/30 bg-warn-bg px-3.5 py-2.5 text-xs text-foreground"
			>
				<AlertTriangle class="mt-0.5 size-4 shrink-0 text-warn" />
				<span>
					Backups stored only on this server are lost with the server. Add an
					off-server destination (S3-compatible: AWS, Cloudflare R2, Backblaze
					B2, MinIO).
				</span>
			</div>
		{/if}

		{#if data?.destinations.length}
			<div class="mt-4 space-y-2">
				<div class="text-xs font-medium text-muted-foreground">
					Destinations
				</div>
				<div class="flex flex-wrap gap-3">
					{#each data.destinations as d (d.id)}
						<label
							class="flex cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-1.5 text-[13px]"
						>
							<input
								type="checkbox"
								checked={selectedDestIds.includes(d.id)}
								onchange={() => toggleDest(d.id)}
								class="size-4 rounded"
							/>
							{#if d.kind === 'local'}
								<HardDrive class="size-3.5 text-muted-foreground" />
							{:else}
								<Cloud class="size-3.5 text-muted-foreground" />
							{/if}
							<span>{d.name}</span>
						</label>
					{/each}
				</div>
			</div>
		{/if}

		<div class="mt-4 flex items-center justify-end gap-2">
			<Button
				variant="outline"
				size="sm"
				disabled={savingSchedule}
				onclick={onSaveSchedule}
			>
				{savingSchedule ? 'Saving…' : 'Save schedule'}
			</Button>
		</div>
	</section>

	<!-- Destinations card -->
	<section
		class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
	>
		<div class="mb-4 flex flex-wrap items-center justify-between gap-3">
			<div>
				<h2 class="text-sm font-semibold text-foreground">Destinations</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					S3-compatible (AWS, Cloudflare R2, Backblaze B2, MinIO) and local copy
					on this server. Use a private bucket and a bucket-scoped access key.
				</p>
			</div>
			<Button
				variant="outline"
				size="sm"
				onclick={() => (showAddDest = !showAddDest)}
			>
				<Plus class="size-3.5" />
				<span>Add destination</span>
			</Button>
		</div>

		{#if showAddDest}
			<div
				class="mb-4 grid grid-cols-1 gap-3 rounded-lg border border-border bg-muted/30 p-4 md:grid-cols-2"
			>
				<div class="space-y-1">
					<label
						for="dest-name"
						class="text-xs font-medium text-muted-foreground"
					>
						Name
					</label>
					<Input
						id="dest-name"
						placeholder="Cloudflare R2"
						bind:value={destName}
					/>
				</div>
				<div class="space-y-1">
					<label
						for="dest-endpoint"
						class="text-xs font-medium text-muted-foreground"
					>
						Endpoint
					</label>
					<Input
						id="dest-endpoint"
						placeholder="https://<account>.r2.cloudflarestorage.com"
						bind:value={destEndpoint}
					/>
				</div>
				<div class="space-y-1">
					<label
						for="dest-region"
						class="text-xs font-medium text-muted-foreground"
					>
						Region (use "auto" for R2)
					</label>
					<Input id="dest-region" placeholder="auto" bind:value={destRegion} />
				</div>
				<div class="space-y-1">
					<label
						for="dest-bucket"
						class="text-xs font-medium text-muted-foreground"
					>
						Bucket
					</label>
					<Input
						id="dest-bucket"
						placeholder="dermaga-backups"
						bind:value={destBucket}
					/>
				</div>
				<div class="space-y-1">
					<label
						for="dest-prefix"
						class="text-xs font-medium text-muted-foreground"
					>
						Path prefix
					</label>
					<Input
						id="dest-prefix"
						placeholder="dermaga"
						bind:value={destPrefix}
					/>
				</div>
				<div class="space-y-1">
					<label
						for="dest-ak"
						class="text-xs font-medium text-muted-foreground"
					>
						Access key
					</label>
					<Input id="dest-ak" bind:value={destAccessKey} />
				</div>
				<div class="space-y-1">
					<label
						for="dest-sk"
						class="text-xs font-medium text-muted-foreground"
					>
						Secret key
					</label>
					<Input id="dest-sk" type="password" bind:value={destSecretKey} />
				</div>
				<label class="flex items-center gap-2 self-end pb-2 text-[13px]">
					<input
						type="checkbox"
						bind:checked={destSSE}
						class="size-4 rounded"
					/>
					<span>Request SSE-S3 encryption where supported</span>
				</label>
				<div class="flex justify-end gap-2 md:col-span-2">
					<Button
						variant="ghost"
						size="sm"
						onclick={() => (showAddDest = false)}
					>
						Cancel
					</Button>
					<Button size="sm" disabled={addingDest} onclick={onAddDest}>
						{addingDest ? 'Adding…' : 'Add destination'}
					</Button>
				</div>
			</div>
		{/if}

		<div class="divide-y divide-border">
			{#each data?.destinations ?? [] as d (d.id)}
				<div class="flex flex-wrap items-center justify-between gap-3 py-3">
					<div class="min-w-0 space-y-0.5">
						<div class="flex items-center gap-2 text-[13px] font-medium">
							{#if d.kind === 'local'}
								<HardDrive class="size-4 text-muted-foreground" />
							{:else}
								<Cloud class="size-4 text-muted-foreground" />
							{/if}
							<span>{d.name}</span>
							{#if d.last_test_ok === true && !d.last_test_warning}
								<span
									class="inline-flex items-center gap-1 rounded-full bg-ok-bg px-2 py-0.5 text-xs font-medium text-ok"
								>
									<CheckCircle2 class="size-3" />
									Connected
								</span>
							{:else if d.kind === 'local'}
								<span
									class="inline-flex items-center rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground"
								>
									Copy kept for {d.local_keep_days} days
								</span>
							{:else if d.last_test_warning}
								<span class="text-xs text-warn">{d.last_test_warning}</span>
							{:else if d.last_test_ok === false && d.last_test_error}
								<span class="text-xs text-err">{d.last_test_error}</span>
							{/if}
						</div>
						<div class="text-xs text-muted-foreground">
							{#if d.kind === 'local'}
								Local copy on this server · currently {formatBytes(
									data?.local_backups_bytes ?? 0
								)}
							{:else}
								<span class="font-mono break-all">
									{d.endpoint}/{d.bucket}{d.prefix ? `/${d.prefix}` : ''}
								</span>
								· region {d.region}
							{/if}
						</div>
					</div>

					<div class="flex items-center gap-2">
						{#if d.kind === 'local'}
							<label for="local-days" class="text-xs text-muted-foreground">
								Keep last
							</label>
							<Input
								id="local-days"
								type="number"
								min="1"
								max="365"
								bind:value={localKeepDays}
								class="h-8 w-20"
							/>
							<span class="text-xs text-muted-foreground">days</span>
							<Button
								variant="outline"
								size="sm"
								disabled={savingLocal}
								onclick={() => onSaveLocalDays(d)}
							>
								Save
							</Button>
						{:else}
							<Button
								variant="outline"
								size="sm"
								disabled={testingId === d.id}
								onclick={() => onTestDest(d)}
							>
								{testingId === d.id ? 'Testing…' : 'Test connection'}
							</Button>
							<Button
								variant="ghost"
								size="sm"
								aria-label={`Delete ${d.name}`}
								onclick={() => onDeleteDest(d)}
							>
								<Trash2 class="size-3.5 text-muted-foreground" />
							</Button>
						{/if}
					</div>
				</div>
			{/each}
		</div>
	</section>

	<!-- Backups table -->
	<section
		class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
	>
		<div class="mb-3 flex items-center justify-between gap-2">
			<h2 class="text-sm font-semibold text-foreground">Backups</h2>
			<span class="text-xs text-muted-foreground">
				{data?.total ?? 0} total
			</span>
		</div>

		{#if !data || data.runs.length === 0}
			<p class="py-6 text-center text-[13px] text-muted-foreground">
				No backups yet. Click <strong>Back up now</strong> or enable a schedule above.
			</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-[13px]">
					<thead class="border-b border-border text-xs text-muted-foreground">
						<tr>
							<th class="py-2 pr-3 font-medium">Started</th>
							<th class="py-2 pr-3 font-medium">Size</th>
							<th class="py-2 pr-3 font-medium">Took</th>
							<th class="py-2 pr-3 font-medium">Where</th>
							<th class="py-2 pr-3 font-medium">Result</th>
							<th class="py-2 text-right font-medium">Actions</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-border">
						{#each data.runs as run (run.id)}
							{@const live = firstLiveTarget(run)}
							<tr>
								<td class="py-2.5 pr-3 whitespace-nowrap">
									{formatTime(run.started_at)}
								</td>
								<td class="py-2.5 pr-3 font-mono whitespace-nowrap">
									{run.size_bytes > 0 ? formatBytes(run.size_bytes) : '—'}
								</td>
								<td class="py-2.5 pr-3 font-mono whitespace-nowrap">
									{formatDuration(run.started_at, run.finished_at)}
								</td>
								<td class="py-2.5 pr-3">
									<div class="flex flex-wrap gap-1.5">
										{#each run.targets as t (t.id)}
											<span
												class="rounded bg-muted px-1.5 py-0.5 text-xs text-foreground"
											>
												{t.destination_name}{#if t.status === 'pruned'}
													(pruned){:else if t.status === 'failed'}
													(failed){/if}
											</span>
										{/each}
									</div>
								</td>
								<td class="py-2.5 pr-3">
									{#if run.status === 'succeeded'}
										<span class="text-ok">Succeeded</span>
									{:else if run.status === 'running'}
										<span class="text-warn">Running…</span>
									{:else}
										<div class="space-y-1">
											<span class="text-err">Failed</span>
											{#if run.error_message}
												<div class="max-w-xs text-xs wrap-anywhere text-err">
													{run.error_message}
												</div>
											{/if}
										</div>
									{/if}
								</td>
								<td class="py-2.5 text-right whitespace-nowrap">
									{#if run.status === 'succeeded' && live && live.status === 'succeeded'}
										<div class="inline-flex items-center gap-1.5">
											<Button
												variant="outline"
												size="sm"
												onclick={() => {
													restoreTarget = { run, target: live }
													restoreConfirm = ''
												}}
											>
												<RotateCcw class="size-3.5" />
												<span>Restore</span>
											</Button>
											<a
												href={backupDownloadUrl(dbId, run.id, live.id)}
												class="inline-flex h-8 items-center gap-1 rounded-md border border-border px-2.5 text-xs hover:bg-muted"
											>
												<Download class="size-3.5" />
												<span>Download</span>
											</a>
										</div>
									{:else if run.status === 'failed'}
										<Button
											variant="outline"
											size="sm"
											disabled={runningNow}
											onclick={onRunNow}
										>
											Retry
										</Button>
									{:else}
										<span class="text-xs text-muted-foreground">—</span>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>

			{#if data.total > pageSize}
				<div class="mt-4 flex items-center justify-between text-xs">
					<Button
						variant="outline"
						size="sm"
						disabled={offset === 0}
						onclick={() => {
							offset = Math.max(0, offset - pageSize)
							load()
						}}
					>
						Previous
					</Button>
					<span class="text-muted-foreground">
						Showing {offset + 1}–{Math.min(offset + pageSize, data.total)} of {data.total}
					</span>
					<Button
						variant="outline"
						size="sm"
						disabled={offset + pageSize >= data.total}
						onclick={() => {
							offset = offset + pageSize
							load()
						}}
					>
						Next
					</Button>
				</div>
			{/if}
		{/if}
	</section>
</div>

{#if restoreTarget}
	<div
		class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
		role="dialog"
		aria-modal="true"
		aria-labelledby="restore-dialog-title"
	>
		<div
			class="w-full max-w-md space-y-4 rounded-xl border border-border bg-card p-5 shadow-lg"
		>
			<h3
				id="restore-dialog-title"
				class="text-base font-semibold text-foreground"
			>
				Restore the backup from {formatTime(restoreTarget.run.started_at)}?
			</h3>
			<p class="text-[13px] text-muted-foreground">
				Replaces everything in database <strong>{dbName}</strong> in one
				transaction. A fresh backup is taken first, so you can go back. Type
				<strong>{dbName}</strong> to confirm.
			</p>
			<Input
				bind:value={restoreConfirm}
				placeholder={dbName}
				aria-label="Confirm database name"
			/>
			<label class="flex items-center gap-2 text-[13px]">
				<input
					type="checkbox"
					bind:checked={restoreClean}
					class="size-4 rounded"
				/>
				<span>
					Drop existing objects before restoring (--clean --if-exists)
				</span>
			</label>
			<div class="flex justify-end gap-2">
				<Button
					variant="outline"
					size="sm"
					disabled={restoring}
					onclick={() => (restoreTarget = null)}
				>
					Cancel
				</Button>
				<Button
					size="sm"
					variant="destructive"
					disabled={restoring || restoreConfirm.trim() !== dbName}
					onclick={onConfirmRestore}
				>
					{restoring ? 'Restoring…' : 'Restore'}
				</Button>
			</div>
		</div>
	</div>
{/if}
