<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		deleteApp,
		getProject,
		listProjects,
		moveApp,
		renameApp,
		startApp,
		stopApp
	} from '#lib/api.js'
	import { appWorkspace } from '#lib/app.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import type { ProjectSummary } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import SettingRow from '#lib/components/molecules/SettingRow.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)
	let stopped = $derived(app.desired_state === 'stopped')

	let which = $state<'stop' | 'move' | 'rename' | 'delete' | null>(null)
	let busy = $state(false)
	let error = $state<string | null>(null)
	let fields = $state<Record<string, string>>({})

	let projects = $state<ProjectSummary[] | null>(null)
	let target = $state('')
	let uses = $state<string[]>([])
	let usedBy = $state<string[]>([])
	let name = $state('')
	let about = $state('')
	let alsoFolders = $state(false)

	function show(dialog: typeof which) {
		error = null
		fields = {}
		which = dialog
	}

	// Runs one action of a dialog; the dialog stays open with the reason when it fails.
	async function act(work: () => Promise<void>) {
		busy = true
		error = null
		fields = {}
		try {
			await work()
			which = null
		} catch (err) {
			fields = (err as { fields?: Record<string, string> }).fields ?? {}
			if (!fields.name && !fields.description)
				error = err instanceof Error ? err.message : 'Nothing was changed.'
		} finally {
			busy = false
		}
	}

	const stop = () =>
		act(async () => {
			await stopApp(app.id)
			pushToast(`${app.name} is stopped`, 'ok')
			await workspace.refresh()
		})

	async function start() {
		await act(async () => {
			await startApp(app.id)
			pushToast(`${app.name} is starting`, 'ok')
			await workspace.refresh()
		})
		if (error) pushToast(error, 'err')
	}

	const and = new Intl.ListFormat('en-GB', { type: 'conjunction' })
	let moveText = $derived(
		[
			uses.length > 0 &&
				`${app.name} loses its connection to ${and.format(uses)} in ${app.project_name}. Connect it again in the new project.`,
			usedBy.length > 0 &&
				`${and.format(usedBy)} in ${app.project_name} ${usedBy.length === 1 ? 'uses' : 'use'} ${app.name} and cannot reach it any more.`
		]
			.filter(Boolean)
			.join(' ') || 'It gets the variables of the new project.'
	)

	async function openMove() {
		show('move')
		projects = null
		try {
			const [res, own] = await Promise.all([
				listProjects(),
				getProject(app.project_id)
			])
			const names = (ids: string[]) =>
				[...own.apps, ...own.databases]
					.filter((p) => ids.includes(p.id))
					.map((p) => p.name)
			uses = names(
				own.links.filter((l) => l.from_app_id === app.id).map((l) => l.to_id)
			)
			usedBy = names(
				own.links.filter((l) => l.to_id === app.id).map((l) => l.from_app_id)
			)
			projects = (res.projects ?? []).filter((p) => p.id !== app.project_id)
			target = projects[0]?.id ?? ''
		} catch (err) {
			error = err instanceof Error ? err.message : 'The projects did not load.'
		}
	}

	const move = () =>
		act(async () => {
			const res = await moveApp(app.id, { project_id: target })
			pushToast(
				res.deployment
					? `${app.name} is starting in ${res.project_name}`
					: `${app.name} is now in ${res.project_name}`,
				'ok'
			)
			if (res.project_vars_lost.length || res.project_vars_gained.length)
				pushToast(
					[
						res.project_vars_lost.length &&
							`It no longer gets ${and.format(res.project_vars_lost)}.`,
						res.project_vars_gained.length &&
							`It also gets ${and.format(res.project_vars_gained)}.`
					]
						.filter(Boolean)
						.join(' '),
					'warn'
				)
			await workspace.refresh()
		})

	function openRename() {
		name = app.name
		about = app.description
		show('rename')
	}

	function rename(e: SubmitEvent) {
		e.preventDefault()
		if (!name.trim()) {
			fields = { name: 'Write a name first.' }
			return
		}
		act(async () => {
			const res = await renameApp(app.id, {
				name: name.trim(),
				description: about.trim()
			})
			pushToast(
				res.deployment
					? `Renamed to ${res.name}. A fresh copy starts with the new name.`
					: 'Saved',
				'ok'
			)
			await workspace.refresh()
		})
	}

	const remove = () =>
		act(async () => {
			await deleteApp(app.id, {
				confirm_name: app.name,
				delete_volumes: alsoFolders
			})
			pushToast(`${app.name} is deleted`, 'ok')
			await goto(`/projects/${encodeURIComponent(app.project_id)}`)
		})
</script>

<ul class="mt-3 max-w-225">
	{#if stopped}
		<SettingRow
			icon="clock"
			title="Start"
			text="It is stopped. It comes back with the same version, files and settings."
		>
			<Button variant="secondary" size="sm" onclick={start} disabled={busy}>
				{busy && !which ? 'Starting…' : 'Start'}
			</Button>
		</SettingRow>
	{:else}
		<SettingRow
			icon="clock"
			title="Stop"
			text={!app.active_release_id
				? 'It is not online yet, so there is nothing to stop.'
				: app.primary_domain
					? `Takes ${app.primary_domain} offline. Files and settings stay.`
					: 'Other parts of the project cannot reach it. Files and settings stay.'}
		>
			<Button
				variant="secondary"
				size="sm"
				disabled={!app.active_release_id}
				onclick={() => show('stop')}
			>
				Stop
			</Button>
		</SettingRow>
	{/if}
	<SettingRow
		icon="folder"
		title="Move to another project"
		text="Addresses and old versions move along."
	>
		<Button variant="secondary" size="sm" onclick={openMove}>Move</Button>
	</SettingRow>
	<SettingRow
		icon="pencil"
		title="Rename"
		text={`Its name inside the project is now ${app.name}.`}
	>
		<Button variant="secondary" size="sm" onclick={openRename}>Rename</Button>
	</SettingRow>
	<SettingRow
		icon="trash"
		tone="err"
		title="Delete"
		text={app.internal_only
			? 'Removes the app and its old versions for good.'
			: 'Removes the app and its addresses for good.'}
	>
		<Button
			variant="destructive"
			size="sm"
			onclick={() => {
				alsoFolders = false
				show('delete')
			}}
		>
			Delete app
		</Button>
	</SettingRow>
</ul>

<ConfirmDialog
	bind:open={() => which === 'stop', (v) => !v && (which = null)}
	title={`Stop ${app.name}?`}
	description={`${
		app.primary_domain
			? `Visitors of ${app.primary_domain} see an error page until you start it again.`
			: 'Nothing can reach it until you start it again.'
	} New code does not go online while it is stopped.`}
	confirmLabel="Stop it"
	destructive
	loading={busy}
	{error}
	onConfirm={stop}
/>

<ConfirmDialog
	bind:open={() => which === 'move', (v) => !v && (which = null)}
	title={`Move ${app.name} to another project`}
	description={moveText}
	confirmLabel="Move"
	disabled={!target}
	loading={busy}
	{error}
	onConfirm={move}
>
	{#if projects?.length}
		<Segmented
			bind:value={target}
			label="New project"
			items={projects.map((p) => [p.id, p.name] as const)}
		/>
	{:else if projects}
		<p class="text-fg2">
			There is no other project yet. Make one on the
			<a href="/projects" class="font-semibold text-accent-text">Projects</a> page
			first.
		</p>
	{/if}
</ConfirmDialog>

<Dialog.Root bind:open={() => which === 'rename', (v) => !v && (which = null)}>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>Rename {app.name}</Dialog.Title>
			<Dialog.Description>
				Other parts of the project use this name to reach it. Change it there
				too.
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={rename} class="grid gap-4.5">
			<FormField label="New name" forId="rename-name" error={fields.name}>
				<Input
					id="rename-name"
					bind:value={name}
					aria-invalid={fields.name ? 'true' : undefined}
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
				/>
			</FormField>
			<FormField
				label="What it does (optional)"
				forId="rename-about"
				error={fields.description}
			>
				<Input
					id="rename-about"
					bind:value={about}
					maxlength={60}
					placeholder={app.internal_only ? 'Private app' : 'The website'}
					aria-invalid={fields.description ? 'true' : undefined}
					autocomplete="off"
				/>
			</FormField>
			{#if error}
				<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">
					{error}
				</p>
			{/if}
			<Dialog.Footer>
				<Button variant="secondary" onclick={() => (which = null)}>
					Cancel
				</Button>
				<Button type="submit" disabled={busy}>
					{busy ? 'Working…' : 'Rename'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog
	bind:open={() => which === 'delete', (v) => !v && (which = null)}
	title={`Delete ${app.name}?`}
	description={`This removes the app, its old versions and its addresses. Kept folders stay until you delete them. You cannot undo this.`}
	confirmLabel="Delete app"
	confirmText={app.name}
	destructive
	loading={busy}
	{error}
	onConfirm={remove}
>
	{#if app.volume_count > 0}
		<CheckLine
			bind:checked={alsoFolders}
			title={`Also delete its ${app.volume_count === 1 ? 'kept folder' : `${app.volume_count} kept folders`}`}
			text="The files in it are gone for good."
		/>
	{/if}
</ConfirmDialog>
