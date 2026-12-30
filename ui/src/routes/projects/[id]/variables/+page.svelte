<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { onMount } from 'svelte'
	import {
		ApiError,
		copyProjectEnv,
		deleteProjectEnv,
		getProjectEnv,
		saveProjectEnv
	} from '#lib/api.js'
	import type { IconName } from '#lib/icons.js'
	import { projectWorkspace } from '#lib/project.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { ProjectEnvResponse, ProjectEnvVarView } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import IconTip from '#lib/components/molecules/IconTip.svelte'

	const workspace = projectWorkspace()
	let project = $derived(workspace.detail.project)

	let env = $state<ProjectEnvResponse | null>(null)
	let loadError = $state<string | null>(null)

	// The dialog that adds a variable (editing is null) or changes one.
	let editOpen = $state(false)
	let editing = $state<ProjectEnvVarView | null>(null)
	let key = $state('')
	let value = $state('')
	let whileBuilding = $state(false)

	let deleteOpen = $state(false)
	let deleteKey = $state('')

	let saving = $state(false)
	let error = $state<string | null>(null)

	async function load() {
		try {
			env = await getProjectEnv(project.id)
			loadError = null
		} catch (err) {
			loadError = err instanceof Error ? err.message : 'The list did not load.'
		}
	}
	onMount(load)

	function usedBy(v: ProjectEnvVarView): string {
		const names = v.shared_with.filter((n) => !v.overridden_by.includes(n))
		return names.join(', ') || 'No app'
	}

	function openEdit(v: ProjectEnvVarView | null) {
		editing = v
		key = v?.key ?? ''
		value = ''
		whileBuilding = v?.build_time ?? false
		error = null
		editOpen = true
	}

	// The list on the server is newer than the one on screen: show the new list, keep what the user
	// typed, and let them decide. Nothing is saved over the other change.
	async function explain(err: unknown): Promise<string> {
		if (err instanceof ApiError && err.status === 409) {
			await load()
			return 'Someone else changed this list, so nothing was saved. The list is up to date now and your text is still here. Check it, then try again.'
		}
		return err instanceof Error ? err.message : 'Nothing was saved.'
	}

	async function save(e: SubmitEvent) {
		e.preventDefault()
		if (!env || saving) return
		const name = key.trim()
		if (!editing && env.variables.some((v) => v.key === name)) {
			error = `${name} is already in the list. Change it there.`
			return
		}
		saving = true
		error = null
		try {
			env = await saveProjectEnv(project.id, {
				version: env.version,
				mode: 'merge',
				variables: [
					{
						key: name,
						...(editing && value === '' ? { keep_value: true } : { value }),
						// Without either use the server refuses it.
						runtime: editing ? editing.runtime || !whileBuilding : true,
						build_time: whileBuilding
					}
				]
			})
			editOpen = false
			pushToast(
				editing
					? 'Saved. It is used from the next version'
					: 'Variable added. It is used from the next version',
				'ok'
			)
		} catch (err) {
			error = await explain(err)
		} finally {
			saving = false
		}
	}

	async function remove() {
		if (!env) return
		saving = true
		error = null
		try {
			env = await deleteProjectEnv(project.id, deleteKey, env.version)
			deleteOpen = false
			pushToast('Variable deleted', 'ok')
		} catch (err) {
			error = await explain(err)
		} finally {
			saving = false
		}
	}

	async function copy(v: ProjectEnvVarView) {
		try {
			const res = await copyProjectEnv(project.id, {
				key: v.key,
				scope: v.runtime ? 'runtime' : 'build_time'
			})
			await navigator.clipboard.writeText(res.value)
			pushToast('Value copied', 'ok')
		} catch (err) {
			pushToast(
				`Not copied: ${err instanceof Error ? err.message : 'the browser refused'}`,
				'err'
			)
		}
	}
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

<div class="mt-7 mb-3 flex flex-wrap items-end gap-x-4 gap-y-3">
	<div class="min-w-0 flex-1 basis-72">
		<h2 class="text-xl font-bold tracking-[-0.01em]">Shared variables</h2>
		<p class="mt-0.5 max-w-190 text-fg2">
			Settings that every app in this project reads, such as a time zone or a
			key. If an app has its own value with the same name, its own value is
			used.
		</p>
	</div>
	<Button size="sm" onclick={() => openEdit(null)} disabled={!env}>
		<Icon name="plus" />
		Add variable
	</Button>
</div>

{#if loadError}
	<div
		role="alert"
		class="mb-3 flex flex-wrap items-center gap-3 rounded-xl bg-err-bg px-6 py-4 text-err"
	>
		<p class="min-w-0 flex-1 basis-60">
			The shared variables did not load: {loadError} Your apps are not affected.
		</p>
		<Button variant="secondary" onclick={load}>Try again</Button>
	</div>
{/if}

{#if !env}
	{#if !loadError}
		<div role="status">
			<span class="sr-only">Loading…</span>
			<Skeleton class="h-44 rounded-xl" />
		</div>
	{/if}
{:else if env.variables.length === 0}
	<EmptyState
		title="No shared variables yet"
		description="Add one when two apps in this project need the same setting."
	/>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Name</Table.Head>
				<Table.Head class="max-sm:hidden">Value</Table.Head>
				<Table.Head class="max-sm:hidden">Used by</Table.Head>
				<Table.Head class="pr-0">
					<span class="sr-only">Actions</span>
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each env.variables as v (v.key)}
				<Table.Row>
					<Table.Cell>
						<span class="font-mono text-xs break-all">{v.key}</span>
						<span class="block text-sm text-muted-foreground sm:hidden">
							{usedBy(v)}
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
					<Table.Cell class="max-sm:hidden">{usedBy(v)}</Table.Cell>
					<Table.Cell class="pr-0">
						<div class="flex justify-end">
							{@render action('Copy value of', v.key, 'copy', () => copy(v))}
							{@render action('Change value of', v.key, 'pencil', () =>
								openEdit(v)
							)}
							{@render action('Delete', v.key, 'trash', () => {
								deleteKey = v.key
								error = null
								deleteOpen = true
							})}
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={env.variables.length}
		limit={env.variables.length}
		offset={0}
		noun={['variable', 'variables']}
		onPageChange={() => {}}
	/>
{/if}

<Dialog.Root bind:open={editOpen}>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>
				{editing ? 'Change value' : 'Add a shared variable'}
			</Dialog.Title>
			<Dialog.Description>
				{editing
					? 'The current value stays hidden. Type a new one to replace it.'
					: `Saved encrypted. Every app in ${project.name} gets it.`}
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={save} class="grid gap-4.5">
			{#if editing}
				<p class="sr-only">{editing.key}</p>
			{:else}
				<FormField label="Name" forId="shared-key">
					<Input
						id="shared-key"
						bind:value={key}
						class="font-mono text-xs"
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
						required
					/>
				</FormField>
			{/if}
			<FormField
				label={editing ? 'New value' : 'Value'}
				forId="shared-value"
				hint={editing ? 'Leave it empty to keep the current value.' : undefined}
			>
				<Input
					id="shared-value"
					bind:value
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
				/>
			</FormField>
			<label class="-mt-1 flex min-h-11 items-start gap-3 py-2.25">
				<input
					type="checkbox"
					bind:checked={whileBuilding}
					class="mt-0.5 size-5 shrink-0 accent-primary"
				/>
				<span>
					<b class="font-semibold">Also needed while building</b>
					<span class="block text-sm text-muted-foreground">
						{editing && !editing.runtime
							? 'Now it is used only while building.'
							: 'Only when the build itself reads it.'}
					</span>
				</span>
			</label>
			{#if error}
				<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">
					{error}
				</p>
			{/if}
			<Dialog.Footer>
				<Button
					variant="secondary"
					onclick={() => (editOpen = false)}
					disabled={saving}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={saving || !key.trim()}>
					{saving ? 'Saving…' : editing ? 'Save' : 'Add'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog
	bind:open={deleteOpen}
	title="Delete this variable?"
	description={`Every app in ${project.name} stops getting it from the next version.`}
	confirmLabel="Delete"
	destructive
	loading={saving}
	{error}
	onConfirm={remove}
/>
