<script lang="ts">
	import { setContext, untrack } from 'svelte'
	import { page } from '$app/state'
	import { goto } from '$app/navigation'
	import { databaseAction, databaseDumpURL, getDatabase } from '#lib/api.js'
	import {
		DATABASE_WORKSPACE,
		databaseStatus,
		type DatabaseWorkspace
	} from '#lib/database.js'
	import { oneAtATime, pollVisible } from '#lib/poll.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { DatabaseDetailResponse } from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import TabNav from '#lib/components/molecules/TabNav.svelte'

	let { children } = $props()

	let id = $derived(page.params.id ?? '')
	let detail = $state<DatabaseDetailResponse | null>(null)
	let error = $state<string | null>(null)

	let restartOpen = $state(false)
	let downloadOpen = $state(false)
	let busy = $state(false)
	let actionError = $state<string | null>(null)
	let form = $state<HTMLFormElement | null>(null)
	let asked = false

	let db = $derived(detail?.database)
	let status = $derived(db ? databaseStatus(db) : null)

	const refresh = oneAtATime(async () => {
		const wanted = id
		try {
			const next = await getDatabase(wanted)
			if (wanted !== id) return
			detail = next
			error = null
		} catch (err) {
			if (wanted !== id) return
			error = err instanceof Error ? err.message : 'The database did not load.'
			if (error === 'database not found') {
				if (db?.operation === 'deleting') goto(`/projects/${db.project_id}`)
				else detail = null
			}
		}
	})
	$effect(() => {
		const wanted = id
		if (untrack(() => detail?.database.id) !== wanted) detail = null
		refresh()
	})
	$effect(() => pollVisible(refresh, 2_000))

	setContext<DatabaseWorkspace>(DATABASE_WORKSPACE, {
		get detail() {
			return detail!
		},
		refresh
	})

	let tabs = $derived(
		[
			['Overview', ''],
			['Backups', '/backups'],
			['Bring data in', '/volumes'],
			['Logs', '/logs'],
			['Variables', '/variables'],
			['Advanced', '/advanced']
		].map(([label, path]) => ({ label, href: `/databases/${id}${path}` }))
	)

	async function act(action: 'start' | 'restart') {
		busy = true
		actionError = null
		try {
			await databaseAction(id, action)
			restartOpen = false
			pushToast(`${db?.name} is ${action}ing`, 'ok')
			refresh()
		} catch (err) {
			actionError = err instanceof Error ? err.message : 'It did not work.'
			if (action === 'start') pushToast(actionError, 'err')
		} finally {
			busy = false
		}
	}

	// A form post lets the browser write the file to disk as it arrives. A download leaves the hidden
	// frame alone, so a page that loads there is a refusal.
	async function download() {
		busy = true
		actionError = null
		try {
			const now = (await getDatabase(id)).database
			if (now.operation) {
				actionError = `${now.name} is busy: ${databaseStatus(now).label.toLowerCase()}. Try again when that is done.`
				return
			}
			asked = true
			form?.submit()
			downloadOpen = false
			pushToast('The download is starting', 'ok')
			setTimeout(refresh, 500)
		} catch (err) {
			actionError = err instanceof Error ? err.message : 'It did not start.'
		} finally {
			busy = false
		}
	}
	function frameLoaded() {
		if (!asked) return
		asked = false
		pushToast('The copy could not be made. The Logs page says why.', 'err')
	}
</script>

<svelte:head>
	<title>{db?.name ?? 'Database'} &bull; dermaga</title>
</svelte:head>

{#if detail && db}
	<div class="flex flex-wrap items-center gap-x-3 gap-y-3">
		<ServiceIcon
			kind="database"
			class="size-12 rounded-[13px] sm:size-15 sm:rounded-[15px]"
		/>
		<div class="min-w-0 flex-1 basis-60 max-sm:basis-40">
			<div class="flex flex-wrap items-center gap-x-3 gap-y-1 sm:gap-x-3.5">
				<h1
					class="text-2xl font-bold tracking-[-0.02em] wrap-anywhere sm:text-4xl sm:tracking-tight"
				>
					{db.name}
				</h1>
				{#if status}<StatusBadge {...status} />{/if}
			</div>
			<p class="mt-0.5 wrap-anywhere text-fg2">
				PostgreSQL {db.version} database. Private, only {db.project_name} can reach
				it
			</p>
		</div>
		<Button
			variant="secondary"
			onclick={() => {
				actionError = null
				downloadOpen = true
			}}
			disabled={db.runtime?.state !== 'running' || db.operation !== ''}
		>
			<Icon name="download" />
			Download a copy
		</Button>
		{#if db.desired_state === 'stopped'}
			<Button
				variant="secondary"
				onclick={() => act('start')}
				disabled={busy || db.operation !== ''}
			>
				Start
			</Button>
		{:else}
			<Button
				variant="secondary"
				onclick={() => {
					actionError = null
					restartOpen = true
				}}
				disabled={db.operation !== ''}
			>
				Restart
			</Button>
		{/if}
	</div>

	<TabNav
		class="mt-3 sm:mt-6"
		ariaLabel="Database"
		activeValue={page.url.pathname.replace(/\/$/, '')}
		items={tabs}
	/>

	{#if error}
		<p role="alert" class="mt-5 rounded-xl bg-warn-bg px-6 py-4 text-warn">
			This page may be old: {error}
		</p>
	{/if}
	{#if db.operation === 'dumping'}
		<div role="status">
			<Notice
				icon="download"
				title="A copy is being downloaded."
				text="Until it is ready, the database cannot be stopped, changed or deleted. Cancel the download in your browser to end it now."
				class="mt-6"
			/>
		</div>
	{:else if db.operation === 'creating'}
		<div role="status">
			<Notice
				icon="clock"
				title="The database is being made."
				text="Downloading PostgreSQL can take a few minutes. You can leave this page."
				class="mt-6"
			/>
		</div>
	{:else if db.operation === 'password'}
		<div role="status">
			<Notice
				icon="key"
				title="The password is being changed."
				text="Connected apps get the new one one after the other. You can leave this page."
				class="mt-6"
			/>
		</div>
	{:else if db.last_error && !db.operation}
		<Notice
			tone="err"
			alert
			title="The last change did not work."
			text={db.last_error}
			class="mt-6"
		/>
	{/if}

	{#key db.id}
		{@render children()}
	{/key}

	<ConfirmDialog
		bind:open={restartOpen}
		title={`Restart ${db.name}?`}
		description="Apps that use it lose the connection for a few seconds."
		confirmLabel="Restart"
		loading={busy}
		error={actionError}
		onConfirm={() => act('restart')}
	/>
	<ConfirmDialog
		bind:open={downloadOpen}
		title="Download a copy of your data?"
		description="You get one file with everything in the database. It keeps working meanwhile."
		confirmLabel="Download copy"
		loading={busy}
		error={actionError}
		onConfirm={download}
	/>
	<form
		bind:this={form}
		method="POST"
		action={databaseDumpURL(db.id)}
		target="database-dump"
		hidden
	></form>
	<iframe
		name="database-dump"
		title="Download"
		class="hidden"
		onload={frameLoaded}
	></iframe>
{:else if error}
	<h1 class="text-2xl font-bold sm:text-4xl">Database</h1>
	<div role="alert" class="mt-5 rounded-xl bg-err-bg px-6 py-4.5 text-err">
		{error}
	</div>
	<Button class="mt-4" variant="secondary" onclick={refresh}>Try again</Button>
{:else}
	<div role="status" class="space-y-6">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-15 w-80 max-w-full" />
		<Skeleton class="h-48 rounded-xl" />
	</div>
{/if}
