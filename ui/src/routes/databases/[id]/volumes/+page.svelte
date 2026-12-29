<script lang="ts">
	import { onMount } from 'svelte'
	import {
		databaseRawFilesURL,
		getDatabase,
		listRestores,
		preRestoreDumpURL,
		putOldDataBack
	} from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import { databaseStatus, databaseWorkspace } from '#lib/database.js'
	import { dayAndTime, fullDate } from '#lib/time.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { RestoreInfo, RestoresResponse } from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import BringDataIn from '#lib/components/organisms/BringDataIn.svelte'

	const workspace = databaseWorkspace()
	let d = $derived(workspace.detail)
	let db = $derived(d.database)
	let running = $derived(db.runtime?.state === 'running')

	const LIMIT = 6
	let list = $state<RestoresResponse | null>(null)
	let loadError = $state<string | null>(null)
	let offset = $state(0)
	let backOpen = $state(false)
	let filesOpen = $state(false)
	let busy = $state(false)
	let error = $state<string | null>(null)
	let form = $state<HTMLFormElement | null>(null)
	let asked = false

	const why = (err: unknown) =>
		err instanceof Error ? err.message : 'no answer from the server'

	async function load() {
		try {
			list = await listRestores(db.id)
			loadError = null
		} catch (err) {
			loadError = `The list did not load: ${why(err)}`
		}
	}
	onMount(load)
	const changed = async () => {
		await Promise.all([load(), workspace.refresh()])
	}

	let done = $derived(list?.restores ?? [])
	let start = $derived(offset < done.length ? offset : 0)
	let old = $derived(list?.pre_restore_dump ?? null)
	// One copy of the old data is kept: the one from before the newest file.
	const canUndo = (r: RestoreInfo) =>
		old !== null && r.id === done.find((x) => x.pre_dump_bytes > 0)?.id

	const BADGE: Record<
		string,
		{ label: string; tone: 'ok' | 'warn' | 'err' | 'muted' }
	> = {
		succeeded: { label: 'Good', tone: 'ok' },
		failed: { label: 'Failed', tone: 'err' },
		cancelled: { label: 'Cancelled', tone: 'muted' },
		running: { label: 'Working', tone: 'warn' }
	}
	const lastLine = (r: RestoreInfo) =>
		r.status === 'failed' ? (r.output.trim().split('\n').at(-1) ?? '') : ''

	// The container knows its own user and database name; the local socket needs no password.
	let command = $derived(
		`podman exec -i ${d.host} sh -c 'pg_restore --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < file.dump`
	)

	async function putBack() {
		busy = true
		error = null
		try {
			await putOldDataBack(db.id, db.name)
			backOpen = false
			pushToast('The old data is back', 'ok')
		} catch (err) {
			error = why(err)
		} finally {
			busy = false
			await changed()
		}
	}

	async function rawFiles() {
		busy = true
		error = null
		try {
			const now = (await getDatabase(db.id)).database
			if (now.operation) {
				error = `${now.name} is busy: ${databaseStatus(now).label.toLowerCase()}. Try again when that is done.`
				return
			}
			asked = true
			form?.submit()
			filesOpen = false
			pushToast(
				'The files are being copied. Your browser saves them after that',
				'ok'
			)
			setTimeout(workspace.refresh, 500)
		} catch (err) {
			error = why(err)
		} finally {
			busy = false
		}
	}
	function frameLoaded() {
		if (!asked) return
		asked = false
		pushToast('The files could not be copied. Activity says why.', 'err')
	}
</script>

<SectionHead
	title="Bring data in from a file"
	text="Use a copy you downloaded here, or one from another PostgreSQL."
/>
<BringDataIn
	targetId={db.id}
	room={d.free_bytes}
	tables={list?.tables ?? null}
	disabled={!running}
	onDone={changed}
/>

<SectionHead title="Done before" class="mt-8" />
{#if loadError}
	<Failure text={loadError} onRetry={load} />
{:else if done.length === 0}
	<p class="text-fg2">
		{list ? 'Nothing was brought in yet.' : 'Loading…'}
	</p>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>When</Table.Head>
				<Table.Head class="max-sm:hidden">File</Table.Head>
				<Table.Head>Status</Table.Head>
				<Table.Head class="pr-0">
					<span class="sr-only">Actions</span>
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each done.slice(start, start + LIMIT) as r (r.id)}
				<Table.Row>
					<Table.Cell>
						{fullDate(new Date(r.started_at))}
						<div class="text-sm text-muted-foreground">By admin</div>
						<span class="font-mono text-xs break-all sm:hidden">
							{r.file_name}
						</span>
					</Table.Cell>
					<Table.Cell class="max-sm:hidden">
						<span class="font-mono text-xs break-all">{r.file_name}</span>
						{#if lastLine(r)}
							<p class="text-sm wrap-anywhere text-muted-foreground">
								{lastLine(r)}
							</p>
						{/if}
					</Table.Cell>
					<Table.Cell>
						<StatusBadge {...BADGE[r.status] ?? BADGE.running} />
					</Table.Cell>
					<Table.Cell class="pr-0">
						<div class="flex justify-end">
							{#if canUndo(r)}
								<Button
									variant="secondary"
									size="sm"
									class="max-sm:h-auto max-sm:whitespace-normal"
									disabled={!running || db.operation !== ''}
									onclick={() => {
										error = null
										backOpen = true
									}}
								>
									Put the old data back
								</Button>
							{/if}
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={done.length}
		limit={LIMIT}
		offset={start}
		noun={['time', 'times']}
		onPageChange={(o) => (offset = o)}
	/>
{/if}

<SectionHead
	title="Raw files"
	text={`The files of the database itself, ${bytes(d.size_bytes)}. Only for experts.`}
>
	<Button
		variant="secondary"
		size="sm"
		disabled={db.operation !== ''}
		onclick={() => {
			error = null
			filesOpen = true
		}}
	>
		Download raw files
	</Button>
</SectionHead>

<MoreOptions>
	{#if old}
		<ul>
			<SettingRow
				title="The copy of the old data"
				text={`From ${dayAndTime(old.created_at)}, ${bytes(old.bytes)}. Kept until the next file.`}
			>
				<Button
					variant="secondary"
					size="sm"
					href={preRestoreDumpURL(db.id)}
					data-sveltekit-reload
				>
					Download the old data
				</Button>
			</SettingRow>
		</ul>
	{/if}
	<div>
		<b class="font-semibold">Bring a file in by hand</b>
		<p class="text-sm text-muted-foreground">
			For a file that is on the server already. Run this there, with an empty
			database.
		</p>
		<code
			class="mt-2 block rounded-[12px] bg-secondary px-4 py-3 font-mono text-xs wrap-anywhere"
		>
			{command}
		</code>
	</div>
	{#each done.filter((r) => r.output.trim()).slice(0, 3) as r (r.id)}
		<details>
			<summary class="cursor-pointer text-sm font-semibold text-accent-text">
				What PostgreSQL said on {fullDate(new Date(r.started_at))}
			</summary>
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<pre
				tabindex="0"
				class="mt-2 max-h-60 overflow-auto rounded-[12px] bg-secondary px-4 py-3 font-mono text-xs whitespace-pre-wrap">{r.output}</pre>
		</details>
	{/each}
</MoreOptions>

<ConfirmDialog
	bind:open={backOpen}
	title="Put the old data back?"
	description={`What is in the copy from ${old ? fullDate(new Date(old.created_at)) : ''} replaces what is in the database now. dermaga keeps a copy of today's data first. Your apps may not answer until it is done.`}
	confirmLabel="Put back"
	confirmText={db.name}
	destructive
	loading={busy}
	{error}
	onConfirm={putBack}
/>
<ConfirmDialog
	bind:open={filesOpen}
	title="Download the raw files?"
	description={`${db.name} stops while its files are copied, ${bytes(d.size_bytes)}. To move your data somewhere else, use “Download a copy” instead.`}
	confirmLabel="Stop and download"
	loading={busy}
	{error}
	onConfirm={rawFiles}
/>
<form
	bind:this={form}
	method="POST"
	action={databaseRawFilesURL(db.id)}
	target="raw-files"
	hidden
></form>
<iframe name="raw-files" title="Raw files" class="hidden" onload={frameLoaded}
></iframe>
