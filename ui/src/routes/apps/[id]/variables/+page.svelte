<script lang="ts">
	import { goto } from '$app/navigation'
	import { onMount } from 'svelte'
	import {
		ApiError,
		copyAppEnv,
		copyProjectEnv,
		getAppEnvExample,
		listAppDatabases,
		listDatabases,
		redeploy,
		updateAppEnv
	} from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { classifyEnvEntries, type EnvFileEntry } from '#lib/envfile.js'
	import type { IconName } from '#lib/icons.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type {
		AppDatabaseLink,
		DatabaseSummary,
		EnvExampleEntry,
		EnvVarInput,
		EnvVarMetadata
	} from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import IconTip from '#lib/components/molecules/IconTip.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import ConnectedDatabases from '#lib/components/organisms/ConnectedDatabases.svelte'
	import FillInDialog from '#lib/components/organisms/FillInDialog.svelte'
	import PasteVariables from '#lib/components/organisms/PasteVariables.svelte'
	import VariableDialog from '#lib/components/organisms/VariableDialog.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	const LIMIT = 6
	const RANK: Record<string, number> = { app: 0, project: 1, reference: 2 }
	let list = $derived(
		app.env
			.filter((v) => !v.overridden)
			.toSorted(
				(a, b) => (RANK[a.source ?? ''] ?? 0) - (RANK[b.source ?? ''] ?? 0)
			)
	)
	let offset = $state(0)
	let start = $derived(offset < list.length ? offset : 0)

	let links = $state<AppDatabaseLink[]>([])
	let databases = $state<DatabaseSummary[]>([])
	let example = $state<EnvExampleEntry[]>([])
	onMount(async () => {
		const [linked, all, file] = await Promise.allSettled([
			listAppDatabases(app.id),
			listDatabases(),
			app.source_type === 'image' ? null : getAppEnvExample(app.id)
		])
		if (linked.status === 'fulfilled') links = linked.value.databases
		if (all.status === 'fulfilled') databases = all.value.databases
		// No example file, or GitHub does not answer: then there is nothing to fill in.
		if (file.status === 'fulfilled') example = file.value?.entries ?? []
	})
	let given = $derived(new Set(links.flatMap((l) => l.vars.map((v) => v.name))))
	let entries = $derived(
		example.map((e) => ({
			...e,
			already_set: given.has(e.key) || app.env.some((v) => v.key === e.key)
		}))
	)
	let missing = $derived(entries.filter((e) => !e.already_set))

	let addOpen = $state(false)
	let editing = $state<EnvVarMetadata | null>(null)
	let pasteOpen = $state(false)
	let fillOpen = $state(false)
	let useOpen = $state(false)
	let deleteOpen = $state(false)
	let deleting = $state<EnvVarMetadata | null>(null)
	let busy = $state(false)
	let error = $state<string | null>(null)

	// The version of the list the dialog was opened with. The page refreshes itself, and a save
	// must not go over a change that the user has not seen.
	let seen = 0
	function opened(set: () => void) {
		seen = app.env_version
		error = null
		set()
	}

	async function save(
		mode: 'merge' | 'replace',
		env: EnvVarInput[],
		done: string
	): Promise<string | null> {
		try {
			await updateAppEnv(app.id, { version: seen, mode, env })
			await workspace.refresh()
			pushToast(done, 'ok')
			return null
		} catch (err) {
			if (err instanceof ApiError && err.status === 409) {
				await workspace.refresh()
				seen = app.env_version
				return 'Someone else changed this list, so nothing was saved. The list is up to date now and your text is still here. Check it, then try again.'
			}
			return err instanceof Error ? err.message : 'Nothing was saved.'
		}
	}
	const merge = (env: EnvVarInput[]) =>
		save('merge', env, 'Saved. It is used from the next version')

	const classify = (list: EnvFileEntry[]) =>
		classifyEnvEntries({ entries: list, skipped: [], invalid: [] }, app.env)
	function pasteNote(list: EnvFileEntry[]): string {
		const c = classify(list)
		const replaced = c.conflict.filter((e) => !e.isReference).map((e) => e.key)
		const kept = c.conflict.filter((e) => e.isReference).map((e) => e.key)
		return [
			`${c.new.length + c.set_by_project.length} new`,
			replaced.length > 0 &&
				`${replaced.length} ${replaced.length === 1 ? 'replaces' : 'replace'} ${replaced.join(', ')}`,
			kept.length > 0 &&
				`${kept.join(', ')} ${kept.length === 1 ? 'stays' : 'stay'} connected to another part`
		]
			.filter(Boolean)
			.join(', ')
	}
	async function paste(list: EnvFileEntry[]): Promise<string | null> {
		const c = classify(list)
		const changes = [...c.new, ...c.set_by_project, ...c.conflict]
			.filter((e) => !e.isReference)
			.map(({ key, value, runtime, build_time }) => ({
				key,
				value,
				runtime,
				build_time
			}))
		return changes.length === 0
			? 'All of these come from another part already, so nothing was added.'
			: merge(changes)
	}

	async function remove() {
		if (!deleting) return
		if (deleting.source === 'project') {
			goto(`/projects/${app.project_id}/variables`)
			return
		}
		busy = true
		// The whole list without this one: the server keeps the values this page never sees.
		error = await save(
			'replace',
			app.env
				.filter((v) => v.source !== 'project' && v.key !== deleting!.key)
				.map((v) =>
					v.reference
						? {
								key: v.key,
								value: '',
								runtime: true,
								build_time: false,
								reference: {
									target_kind: v.reference.target_kind,
									target_id: v.reference.target_id,
									field: v.reference.field
								}
							}
						: {
								key: v.key,
								value: '',
								keep_value: true,
								runtime: v.runtime,
								build_time: v.build_time
							}
				),
			'Variable deleted'
		)
		busy = false
		if (!error) deleteOpen = false
	}

	async function copy(v: EnvVarMetadata) {
		try {
			const what = {
				key: v.key,
				scope: v.runtime ? 'runtime' : 'build_time'
			}
			const res = await (v.source === 'project'
				? copyProjectEnv(app.project_id, what)
				: copyAppEnv(app.id, what))
			await navigator.clipboard.writeText(res.value)
			pushToast('Value copied', 'ok')
		} catch (err) {
			pushToast(
				`Not copied: ${err instanceof Error ? err.message : 'the browser refused'}`,
				'err'
			)
		}
	}

	async function useNow() {
		busy = true
		error = null
		const res = await redeploy(app.id)
		busy = false
		if (!res.ok || !res.data) {
			error =
				Object.values(res.fields ?? {})[0] ?? res.error ?? 'It was not started.'
			return
		}
		goto(`/deployments/${encodeURIComponent(res.data.id)}`)
	}

	const from = (v: EnvVarMetadata) =>
		v.source === 'project'
			? `Project ${v.source_name}`
			: v.reference
				? v.reference.target_name || 'A part that is gone'
				: 'You'
	const names = new Intl.ListFormat('en-GB', { type: 'conjunction' })
	let gone = $derived(missing.slice(0, 3).map((e) => e.key))
	let missingNames = $derived(
		names.format(
			missing.length > 3 ? [...gone, `${missing.length - 3} more`] : gone
		)
	)
</script>

{#snippet action(
	label: string,
	name: string,
	icon: IconName,
	onclick: () => void
)}
	<IconTip {label}>
		{#snippet children({ props })}
			<Button
				{...props}
				variant="ghost"
				size="icon"
				aria-label={`${label} ${name}`}
				{onclick}
			>
				<Icon name={icon} class="size-5" />
			</Button>
		{/snippet}
	</IconTip>
{/snippet}

{#each links as l (l.database_id)}
	<Notice
		icon="database"
		title={`Connected to the database ${l.database_name}.`}
		text={`${app.name} gets the address and the password by itself, so you never copy them.`}
		class="mt-6"
	>
		<Button
			variant="link"
			size="sm"
			class="h-auto min-h-9.5 max-w-full wrap-anywhere whitespace-normal"
			href={`/databases/${l.database_id}`}
		>
			Open {l.database_name}
		</Button>
	</Notice>
{/each}

<SectionHead
	title="Variables"
	text="Settings and secrets your app reads when it starts. Values stay hidden."
	class="mt-6.5"
>
	<div class="flex flex-wrap items-center gap-2.5">
		<Button
			variant="secondary"
			size="sm"
			onclick={() => opened(() => (pasteOpen = true))}
		>
			Paste many
		</Button>
		<Button
			size="sm"
			onclick={() =>
				opened(() => {
					editing = null
					addOpen = true
				})}
		>
			<Icon name="plus" />
			Add variable
		</Button>
	</div>
</SectionHead>

{#if missing.length > 0}
	<Notice
		tone="warn"
		title={missing.length === 1
			? '1 name from your code has no value yet:'
			: `${missing.length} names from your code have no value yet:`}
		text={missingNames}
		class="mt-1"
	>
		<Button
			variant="plain"
			size="sm"
			onclick={() => opened(() => (fillOpen = true))}
		>
			Fill in
		</Button>
	</Notice>
{/if}

{#if list.length === 0}
	<EmptyState
		title="No variables yet"
		description={`Add one when ${app.name} needs a setting or a secret.`}
	/>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Name</Table.Head>
				<Table.Head class="max-sm:hidden">Value</Table.Head>
				<Table.Head class="max-sm:hidden">Comes from</Table.Head>
				<Table.Head class="pr-0">
					<span class="sr-only">Actions</span>
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each list.slice(start, start + LIMIT) as v (v.key)}
				<Table.Row>
					<Table.Cell>
						<span class="font-mono text-xs break-all">{v.key}</span>
						<span class="block text-sm text-muted-foreground sm:hidden">
							{from(v)}
						</span>
					</Table.Cell>
					<Table.Cell class="max-sm:hidden">
						<span
							aria-hidden="true"
							class="tracking-[2px] text-muted-foreground"
						>
							••••••••••
						</span>
						<span class="sr-only">Hidden</span>
					</Table.Cell>
					<Table.Cell class="max-sm:hidden">
						{from(v)}
						{#if v.build_time}
							<span class="text-sm text-muted-foreground">
								({v.runtime ? 'also' : 'only'} while building)
							</span>
						{/if}
					</Table.Cell>
					<Table.Cell class="pr-0">
						<div class="flex justify-end">
							{@render action('Copy value of', v.key, 'copy', () => copy(v))}
							{@render action('Change value of', v.key, 'pencil', () =>
								opened(() => {
									editing = v
									addOpen = true
								})
							)}
							{@render action('Delete', v.key, 'trash', () =>
								opened(() => {
									deleting = v
									deleteOpen = true
								})
							)}
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={list.length}
		limit={LIMIT}
		offset={start}
		noun={['variable', 'variables']}
		onPageChange={(o) => (offset = o)}
	/>
{/if}

<div class="mt-5.5 flex flex-wrap items-center gap-x-4 gap-y-3">
	<p class="min-w-0 flex-1 basis-60 text-fg2">
		Changes are used from the next version.
	</p>
	<Button onclick={() => opened(() => (useOpen = true))}>
		Save and use now
	</Button>
</div>

<MoreOptions>
	<ConnectedDatabases {app} bind:links {databases} />
</MoreOptions>

<VariableDialog
	bind:open={addOpen}
	{app}
	{editing}
	onSave={(change) => merge([change])}
/>
<PasteVariables
	bind:open={pasteOpen}
	title="Paste many at once"
	text="One per line, as in a .env file."
	note={pasteNote}
	onAdd={paste}
/>
<FillInDialog bind:open={fillOpen} {entries} onSave={merge} />
<ConfirmDialog
	bind:open={deleteOpen}
	title="Delete this variable?"
	description={deleting?.source === 'project'
		? `${deleting.key} belongs to the project ${deleting.source_name}, and its other apps use it too. Delete it in the shared variables.`
		: `${app.name} stops getting it from the next version.`}
	confirmLabel={deleting?.source === 'project'
		? 'Open shared variables'
		: 'Delete'}
	destructive={deleting?.source !== 'project'}
	loading={busy}
	{error}
	onConfirm={remove}
/>
<ConfirmDialog
	bind:open={useOpen}
	title="Use the new values?"
	description={app.volume_count > 0
		? `${app.name} gets a new version with the new values. When it is ready, the app is away for a few seconds.`
		: `${app.name} gets a new version with the new values. The version that is online keeps working until the new one is ready.`}
	confirmLabel="Use them"
	loading={busy}
	{error}
	onConfirm={useNow}
/>
