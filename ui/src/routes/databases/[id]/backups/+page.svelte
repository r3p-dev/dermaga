<script lang="ts">
	import { onMount } from 'svelte'
	import {
		backupDownloadUrl,
		deleteBackupDestination,
		getDatabaseBackups,
		restoreFromBackup,
		runBackupNow,
		saveBackupSchedule,
		testBackupDestination,
		updateLocalKeepDays,
		type BackupDestinationView,
		type BackupRun,
		type BackupSchedule,
		type DatabaseBackupsResponse
	} from '#lib/backups.js'
	import { bytes } from '#lib/app.js'
	import { databaseWorkspace, safetyNews } from '#lib/database.js'
	import { pollVisible } from '#lib/poll.js'
	import { fullDate } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Switch } from '#lib/components/ui/switch/index.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import SelectMenu from '#lib/components/molecules/SelectMenu.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import TechnicalDetails from '#lib/components/molecules/TechnicalDetails.svelte'
	import AddBackupPlaceDialog from '#lib/components/organisms/AddBackupPlaceDialog.svelte'

	const workspace = databaseWorkspace()
	let d = $derived(workspace.detail)
	let db = $derived(d.database)
	let ready = $derived(db.runtime?.state === 'running' && db.operation === '')

	const LIMIT = 4
	let data = $state<DatabaseBackupsResponse | null>(null)
	let loadError = $state<string | null>(null)
	let offset = $state(0)

	const why = (err: unknown) =>
		err instanceof Error ? err.message : 'no answer from the server'

	async function load() {
		const wanted = offset
		try {
			const next = await getDatabaseBackups(db.id, LIMIT, wanted)
			if (wanted !== offset) return
			data = next
			loadError = null
		} catch (err) {
			if (wanted === offset) loadError = `The backups did not load: ${why(err)}`
		}
	}
	onMount(() => {
		load()
		return pollVisible(load, 4000)
	})
	const changed = async () => {
		await Promise.all([load(), workspace.refresh()])
	}

	let plan = $derived(data?.schedule ?? null)
	let places = $derived(data?.destinations ?? [])
	let news = $derived(safetyNews(d.backup))
	let often = $derived(
		plan?.schedule_kind === 'interval'
			? plan.interval_hours === 1
				? 'every hour'
				: `every ${plan.interval_hours} hours`
			: `every day at ${plan?.daily_time}`
	)
	const days = (n: number) => `${n} ${n === 1 ? 'day' : 'days'}`
	const copies = (n: number) => `${n} ${n === 1 ? 'backup' : 'backups'}`

	let busy = $state(false)
	let error = $state<string | null>(null)

	// Every dialog and button goes through here: one at a time, with one place for its error.
	async function act(work: () => Promise<unknown>, done = '') {
		busy = true
		error = null
		try {
			await work()
			if (done) pushToast(done, 'ok')
			return true
		} catch (err) {
			error = why(err)
			return false
		} finally {
			busy = false
			await changed()
		}
	}
	const toastIt = async (work: Promise<boolean>) => {
		if (!(await work)) pushToast(error ?? 'It did not work', 'err')
	}

	const savePlan = (change: Partial<BackupSchedule>) => {
		const p = { ...plan!, ...change }
		return saveBackupSchedule(db.id, {
			enabled: p.enabled,
			schedule_kind: p.schedule_kind,
			daily_time: p.daily_time,
			interval_hours: p.interval_hours,
			keep_count: p.keep_count,
			destination_ids: p.destination_ids ?? []
		})
	}
	const turn = (on: boolean) =>
		toastIt(
			act(
				() =>
					savePlan({
						enabled: on,
						destination_ids: plan!.destination_ids?.length
							? plan!.destination_ids
							: places.map((p) => p.id)
					}),
				on ? 'Automatic backups are on' : 'Automatic backups are off'
			)
		)

	// When and how long
	let planOpen = $state(false)
	let kind = $state<'daily' | 'interval'>('daily')
	let time = $state('')
	let hours = $state('')
	let keep = $state('')
	let wrong = $state<Record<string, string>>({})
	function openPlan() {
		if (!plan) return
		kind = plan.schedule_kind
		time = plan.daily_time
		hours = String(plan.interval_hours)
		keep = copies(plan.keep_count)
		wrong = {}
		error = null
		planOpen = true
	}
	const count = (text: string, most: number) => {
		const n = Number(/^\s*(\d{1,3})(?:\s+[a-z]+)?\s*$/i.exec(text)?.[1] ?? 0)
		return n >= 1 && n <= most ? n : 0
	}
	async function keepPlan() {
		const n = count(keep, 365)
		const h = count(hours, 24)
		wrong = {
			...(n ? {} : { keep: 'Write a number from 1 to 365.' }),
			...(kind === 'interval' && !h
				? { hours: 'Write a number from 1 to 24.' }
				: {}),
			...(kind === 'daily' && !/^([01]?\d|2[0-3]):[0-5]\d$/.test(time.trim())
				? { time: 'Write a time, such as 02:00.' }
				: {})
		}
		if (Object.keys(wrong).length) return
		if (
			await act(
				() =>
					savePlan({
						schedule_kind: kind,
						daily_time:
							kind === 'daily'
								? time.trim().padStart(5, '0')
								: plan!.daily_time,
						interval_hours: h || plan!.interval_hours,
						keep_count: n
					}),
				'Saved'
			)
		)
			planOpen = false
	}

	// Places
	let addOpen = $state(false)
	let testing = $state('')
	let removing = $state<BackupDestinationView | null>(null)
	let removeOpen = $state(false)
	let localOpen = $state(false)
	let localDays = $state('')
	let local = $derived(places.find((p) => p.kind === 'local'))
	const used = (p: BackupDestinationView) =>
		(plan?.destination_ids ?? []).includes(p.id)

	async function test(p: BackupDestinationView) {
		testing = p.id
		await toastIt(
			act(async () => {
				const res = await testBackupDestination(p.id)
				if (res.public_warning)
					pushToast(res.warning_message || `${p.name} is public`, 'err')
				else pushToast(`${p.name} works`, 'ok')
			})
		)
		testing = ''
	}
	const use = (p: BackupDestinationView, on: boolean) =>
		toastIt(
			act(
				() =>
					savePlan({
						destination_ids: on
							? [...(plan!.destination_ids ?? []), p.id]
							: (plan!.destination_ids ?? []).filter((id) => id !== p.id)
					}),
				on
					? `Backups of ${db.name} also go to ${p.name}`
					: `Backups of ${db.name} no longer go to ${p.name}`
			)
		)
	async function added(p: BackupDestinationView, warning: string) {
		const saved = await act(() =>
			savePlan({ destination_ids: [...(plan?.destination_ids ?? []), p.id] })
		)
		if (!saved)
			pushToast(`${p.name} is saved, but not used yet: ${error}`, 'err')
		else
			pushToast(
				warning || `${p.name} works and is saved`,
				warning ? 'err' : 'ok'
			)
	}
	function placeLook(p: BackupDestinationView): {
		text: string
		label: string
		tone: 'ok' | 'warn' | 'err' | 'muted'
	} {
		const unused = plan && !used(p) ? ` Not used for ${db.name}.` : ''
		if (p.kind === 'local')
			return {
				text: `For a quick restore. Kept for ${days(p.local_keep_days)}.${unused}`,
				label: '',
				tone: 'ok'
			}
		if (p.last_test_ok === false)
			return {
				text: `${p.last_test_error || 'It did not answer.'}${unused}`,
				label: 'Failed',
				tone: 'err'
			}
		if (p.last_test_warning)
			return {
				text: `${p.last_test_warning}${unused}`,
				label: 'Public',
				tone: 'warn'
			}
		return {
			text: `Another place, so your data survives if this server is lost.${unused}`,
			label: p.last_test_ok ? 'Connected' : 'Not tested',
			tone: p.last_test_ok ? 'ok' : 'muted'
		}
	}

	// Backups
	let nowOpen = $state(false)
	let backOpen = $state(false)
	let back = $state<BackupRun | null>(null)
	let from = $state('')
	let clean = $state(true)
	const kept = (r: BackupRun) =>
		r.targets.filter((t) => t.status === 'succeeded')
	// The copy on this server is the quickest one.
	const nearest = (r: BackupRun) =>
		kept(r).find((t) => t.destination_kind === 'local') ?? kept(r)[0]

	function openRestore(r: BackupRun) {
		back = r
		from = nearest(r)?.id ?? ''
		clean = true
		error = null
		backOpen = true
	}
	const backUp = () => act(() => runBackupNow(db.id), 'The backup has started')

	function look(r: BackupRun): {
		label: string
		tone: 'ok' | 'warn' | 'err' | 'muted'
		pulse?: boolean
	} {
		if (r.status === 'running')
			return { label: 'Working', tone: 'warn', pulse: true }
		if (r.status === 'failed') return { label: 'Failed', tone: 'err' }
		return kept(r).length
			? { label: 'Good', tone: 'ok' }
			: { label: 'Removed', tone: 'muted' }
	}
	// A good backup can still have missed one of its places.
	const trouble = (r: BackupRun) => {
		if (r.status === 'failed') return r.error_message ?? ''
		const missed = r.targets.find((t) => t.status === 'failed')
		return missed
			? `Not in ${missed.destination_name}: ${missed.error_message ?? 'it did not answer'}`
			: ''
	}
	function took(r: BackupRun): string {
		const s = Math.round(
			(Date.parse(r.finished_at ?? '') - Date.parse(r.started_at)) / 1000
		)
		if (!(s >= 0)) return 'Not known'
		return s < 60 ? `${s} seconds` : `${Math.round(s / 60)} minutes`
	}
</script>

{#if loadError}
	<div class="mt-6.5"><Failure text={loadError} onRetry={load} /></div>
{/if}

{#if plan}
	<section
		class={[
			'mt-6.5 flex flex-wrap items-center gap-x-6 gap-y-3 rounded-[20px] px-7 py-5.5',
			plan.enabled ? 'bg-ok-bg' : 'bg-warn-bg'
		]}
	>
		<div class="min-w-0 flex-1 basis-60">
			<h2 class="text-[20px]/7.5 font-bold">
				{plan.enabled ? `Backed up ${often}` : 'No automatic backup'}
			</h2>
			<p class="text-fg2">
				{plan.enabled
					? `The last ${copies(plan.keep_count)} are kept. Your database keeps working meanwhile.`
					: `Turn it on for a backup ${often}.`}
			</p>
		</div>
		<Switch
			aria-label="Automatic backup"
			bind:checked={() => plan.enabled, turn}
			disabled={busy}
		/>
		<Button variant="plain" onclick={openPlan}>Change</Button>
		<Button
			disabled={!ready}
			onclick={() => {
				error = null
				nowOpen = true
			}}
		>
			Back up now
		</Button>
	</section>
	{#if ['failed', 'late', 'local'].includes(d.backup.state)}
		<Notice
			tone={d.backup.state === 'failed' ? 'err' : 'warn'}
			title={`${news.title}.`}
			text={news.text}
			class="mt-4"
		/>
	{/if}

	<SectionHead title="Where they are kept" class="mt-7.5">
		<Button variant="secondary" size="sm" onclick={() => (addOpen = true)}>
			<Icon name="plus" class="size-4.5" />
			Add a place
		</Button>
	</SectionHead>
	<ul>
		{#each places as p (p.id)}
			{@const l = placeLook(p)}
			<SettingRow
				title={p.kind === 'local' ? 'This server' : p.name}
				text={l.text}
				icon={p.kind === 'local' ? 'server' : 'add-files'}
				tone={p.kind === 'local'
					? 'muted'
					: l.tone === 'warn'
						? 'muted'
						: l.tone}
			>
				{#if l.label}<StatusBadge label={l.label} tone={l.tone} />{/if}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button
								{...props}
								variant="ghost"
								size="icon"
								aria-label={`More for ${p.kind === 'local' ? 'this server' : p.name}`}
							>
								<Icon name="more" stroke={3} class="size-5.5" />
							</Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" sideOffset={6} class="w-62.5">
						{#if p.kind === 'local'}
							<DropdownMenu.Item
								onSelect={() => {
									localDays = String(p.local_keep_days)
									wrong = {}
									error = null
									localOpen = true
								}}
							>
								Change how long
							</DropdownMenu.Item>
						{:else}
							<DropdownMenu.Item
								disabled={testing !== ''}
								onSelect={() => test(p)}
							>
								{testing === p.id ? 'Testing…' : 'Test it'}
							</DropdownMenu.Item>
						{/if}
						<DropdownMenu.Item onSelect={() => use(p, !used(p))}>
							{used(p) ? `Do not use for ${db.name}` : `Use for ${db.name}`}
						</DropdownMenu.Item>
						{#if p.kind !== 'local'}
							<DropdownMenu.Item
								class="text-err"
								onSelect={() => {
									removing = p
									error = null
									removeOpen = true
								}}
							>
								Remove this place
							</DropdownMenu.Item>
						{/if}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</SettingRow>
		{/each}
	</ul>

	<SectionHead title="Your backups" class="mt-6" />
	{#if data!.runs.length === 0}
		<p class="text-fg2">No backups yet. Make the first one now.</p>
	{:else}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>Made</Table.Head>
					<Table.Head class="max-sm:hidden">Size</Table.Head>
					<Table.Head>Status</Table.Head>
					<Table.Head class="pr-0">
						<span class="sr-only">Actions</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each data!.runs as r (r.id)}
					{@const size =
						r.status !== 'failed' && r.size_bytes > 0
							? bytes(r.size_bytes)
							: 'None'}
					{@const copy = nearest(r)}
					<Table.Row>
						<Table.Cell>
							{fullDate(new Date(r.started_at))}
							{#if trouble(r)}
								<div class="text-sm wrap-anywhere text-muted-foreground">
									{trouble(r)}
								</div>
							{/if}
							<div class="text-sm text-muted-foreground sm:hidden">{size}</div>
						</Table.Cell>
						<Table.Cell
							class={[
								'max-sm:hidden',
								size === 'None' && 'text-sm text-muted-foreground'
							]}
						>
							{size}
						</Table.Cell>
						<Table.Cell><StatusBadge {...look(r)} /></Table.Cell>
						<Table.Cell class="pr-0">
							<div
								class="flex justify-end gap-3 max-sm:flex-col max-sm:gap-1.5"
							>
								{#if r.status === 'failed'}
									<Button
										variant="secondary"
										size="sm"
										disabled={!ready || busy}
										onclick={() => toastIt(backUp())}
									>
										Try again
									</Button>
								{:else if copy}
									<Button
										variant="secondary"
										size="sm"
										disabled={!ready}
										onclick={() => openRestore(r)}
									>
										Restore
									</Button>
									<Button
										variant="link"
										size="sm"
										href={backupDownloadUrl(db.id, r.id, copy.id)}
										data-sveltekit-reload
									>
										Download
									</Button>
								{/if}
							</div>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<TablePagination
			total={data!.total}
			limit={LIMIT}
			{offset}
			noun={['backup', 'backups']}
			onPageChange={(o) => {
				offset = o
				load()
			}}
		/>
	{/if}
{:else if !loadError}
	<p class="mt-6.5 text-fg2">Loading…</p>
{/if}

<ConfirmDialog
	bind:open={nowOpen}
	title="Back up now?"
	description={`Makes the same backup as ${plan?.schedule_kind === 'interval' ? 'the automatic one' : 'every night'}. The database keeps working.`}
	confirmLabel="Back up now"
	loading={busy}
	{error}
	onConfirm={async () => {
		if (await backUp()) nowOpen = false
	}}
/>
<AddBackupPlaceDialog
	bind:open={addOpen}
	folder={`${db.name}/`}
	onAdded={added}
/>
<ConfirmDialog
	bind:open={planOpen}
	title="When and how long"
	description=""
	confirmLabel="Save"
	loading={busy}
	{error}
	onConfirm={keepPlan}
>
	<div class="grid gap-4.5">
		{#if kind === 'daily'}
			<FormField label="Every day at" forId="plan-time" error={wrong.time}>
				<Input
					id="plan-time"
					aria-invalid={wrong.time ? 'true' : undefined}
					autocomplete="off"
					bind:value={time}
				/>
			</FormField>
		{:else}
			<FormField
				label="Hours between two backups"
				forId="plan-hours"
				error={wrong.hours}
			>
				<Input
					id="plan-hours"
					aria-invalid={wrong.hours ? 'true' : undefined}
					inputmode="numeric"
					autocomplete="off"
					bind:value={hours}
				/>
			</FormField>
		{/if}
		<FormField label="Keep the last" forId="plan-keep" error={wrong.keep}>
			<Input
				id="plan-keep"
				aria-invalid={wrong.keep ? 'true' : undefined}
				autocomplete="off"
				bind:value={keep}
			/>
		</FormField>
		<MoreOptions class="mt-1">
			<FormField
				label="How often"
				forId="plan-kind"
				hint="Times are in the time zone of the server."
			>
				<SelectMenu
					id="plan-kind"
					label="How often"
					items={[
						['daily', 'Once a day'],
						['interval', 'Every few hours']
					]}
					bind:value={kind}
				/>
			</FormField>
		</MoreOptions>
	</div>
</ConfirmDialog>
<ConfirmDialog
	bind:open={localOpen}
	title="How long on this server?"
	description={`Older copies are deleted here, for every database. They use ${bytes(data?.local_backups_bytes ?? 0)} now.`}
	confirmLabel="Save"
	loading={busy}
	{error}
	onConfirm={async () => {
		const n = count(localDays, 365)
		wrong = n ? {} : { local: 'Write a number of days, such as 3.' }
		if (
			n &&
			local &&
			(await act(() => updateLocalKeepDays(local.id, n), 'Saved'))
		)
			localOpen = false
	}}
>
	<FormField label="Days" forId="local-days" error={wrong.local}>
		<Input
			id="local-days"
			aria-invalid={wrong.local ? 'true' : undefined}
			inputmode="numeric"
			autocomplete="off"
			bind:value={localDays}
		/>
	</FormField>
</ConfirmDialog>
<ConfirmDialog
	bind:open={removeOpen}
	title={`Remove ${removing?.name}?`}
	description="No new backups go there, for any database, and you cannot restore from it here. The files that are there stay."
	confirmLabel="Remove"
	destructive
	loading={busy}
	{error}
	onConfirm={async () => {
		if (
			removing &&
			(await act(
				() => deleteBackupDestination(removing!.id),
				`${removing.name} is removed`
			))
		)
			removeOpen = false
	}}
/>
<ConfirmDialog
	bind:open={backOpen}
	title={`Go back to ${back ? fullDate(new Date(back.started_at)) : ''}?`}
	description={`The tables in this backup replace the ones in the database. What changed in them after ${back ? fullDate(new Date(back.started_at)).split(', ').at(-1) : ''} is gone. dermaga makes a fresh copy first, so you can undo it. Your apps may not answer until it is done.`}
	confirmLabel="Restore"
	confirmText={db.name}
	destructive
	loading={busy}
	{error}
	onConfirm={async () => {
		const name = db.name
		if (
			back &&
			(await act(
				() => restoreFromBackup(db.id, back!.id, from, name, clean),
				`${name} is back to the backup`
			))
		)
			backOpen = false
	}}
>
	{#if back}
		<MoreOptions class="">
			{#if kept(back).length > 1}
				<FormField label="Take it from" forId="restore-from">
					<SelectMenu
						id="restore-from"
						label="Take it from"
						items={kept(back).map(
							(t) =>
								[
									t.id,
									t.destination_kind === 'local'
										? 'This server'
										: t.destination_name
								] as const
						)}
						bind:value={from}
					/>
				</FormField>
			{/if}
			<CheckLine
				bind:checked={clean}
				id="restore-clean"
				title="Replace what is already there"
				text="Without this it only works in an empty database."
			/>
			<TechnicalDetails
				class=""
				items={[
					['File', back.file_name],
					['Took', took(back)],
					['SHA-256', back.sha256]
				]}
			/>
		</MoreOptions>
	{/if}
</ConfirmDialog>
