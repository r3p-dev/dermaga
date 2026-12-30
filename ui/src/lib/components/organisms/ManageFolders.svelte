<script lang="ts">
	import {
		attachAppVolume,
		createVolume,
		deleteVolume,
		describeVolume,
		detachAppVolume
	} from '#lib/api.js'
	import { bytes } from '#lib/app.js'
	import type {
		AppDetailResponse,
		AppVolumeInfo,
		VolumeInfo
	} from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import CheckLine from '#lib/components/molecules/CheckLine.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import Segmented from '#lib/components/molecules/Segmented.svelte'
	import SelectMenu from '#lib/components/molecules/SelectMenu.svelte'

	let {
		app,
		folders,
		all,
		onChange
	}: {
		app: AppDetailResponse
		folders: AppVolumeInfo[]
		all: VolumeInfo[]
		onChange: () => Promise<void>
	} = $props()

	let free = $derived(all.filter((v) => !v.app_id && !v.database_name))
	let mode = $state<'new' | 'old'>('new')
	let name = $state('')
	let chosen = $state('')
	let existing = $derived(chosen || (free[0]?.id ?? ''))
	let mount = $state('')
	let what = $state('')
	let readOnly = $state(false)
	let loose = $state('')

	let busy = $state(false)
	let error = $state<string | null>(null)
	let said = $state<string | null>(null)

	async function run(work: () => Promise<unknown>, done: string) {
		busy = true
		error = said = null
		try {
			await work()
			await onChange()
			said = done
			return true
		} catch (err) {
			error = err instanceof Error ? err.message : 'Nothing was changed.'
			return false
		} finally {
			busy = false
		}
	}

	async function keep(e: SubmitEvent) {
		e.preventDefault()
		const place = { mount_path: mount.trim(), read_only: readOnly }
		const ok = await run(
			() =>
				attachAppVolume(
					app.id,
					mode === 'new'
						? { ...place, name: name.trim(), description: what.trim() }
						: { ...place, volume_id: existing }
				),
			`${app.name} uses the folder from its next version.`
		)
		if (!ok) return
		name = mount = what = ''
		readOnly = false
	}

	let editOpen = $state(false)
	let editing = $state<AppVolumeInfo | null>(null)
	let text = $state('')
	async function describe(e: SubmitEvent) {
		e.preventDefault()
		if (
			await run(() => describeVolume(editing!.volume_id, text.trim()), 'Saved.')
		)
			editOpen = false
	}

	let deleteOpen = $state(false)
	let deleting = $state<VolumeInfo | null>(null)
	async function remove() {
		const v = deleting!
		if (
			await run(
				() => deleteVolume(v.id, { confirm_name: v.name }),
				`${v.name} is deleted.`
			)
		)
			deleteOpen = false
	}
</script>

<div class="grid gap-7">
	{#if said}
		<p role="status" class="rounded-lg bg-ok-bg px-4 py-3 text-ok">{said}</p>
	{/if}
	{#if error && !editOpen && !deleteOpen}
		<p
			role="alert"
			class="rounded-lg bg-err-bg px-4 py-3 wrap-anywhere text-err"
		>
			{error}
		</p>
	{/if}

	{#if folders.length > 0}
		<section>
			<h3 class="font-semibold">Folders of {app.name}</h3>
			<ul>
				{#each folders as f (f.id)}
					<li
						class="flex flex-wrap items-center gap-3 border-b border-border py-3"
					>
						<p class="min-w-0 flex-1 basis-60">
							<b class="font-semibold wrap-anywhere">{f.volume_name}</b>
							<span class="block text-sm wrap-anywhere text-muted-foreground">
								{f.description || 'No description'}
							</span>
						</p>
						<Button
							variant="link"
							size="sm"
							aria-label={`Describe ${f.volume_name}`}
							onclick={() => {
								editing = f
								text = f.description
								error = null
								editOpen = true
							}}
						>
							Describe
						</Button>
						<Button
							variant="secondary"
							size="sm"
							disabled={busy}
							aria-label={`Disconnect ${f.volume_name}`}
							onclick={() =>
								run(
									() => detachAppVolume(app.id, f.volume_id),
									`${f.volume_name} is disconnected from the next version. Its files stay on the server.`
								)}
						>
							Disconnect
						</Button>
					</li>
				{/each}
			</ul>
		</section>
	{/if}

	<form onsubmit={keep} class="grid max-w-2xl gap-4.5">
		<div>
			<h3 class="font-semibold">Keep another folder</h3>
			<p class="text-sm text-muted-foreground">
				An app with kept folders is away for a few seconds at every update: two
				copies must not write in the same folder.
			</p>
		</div>
		{#if free.length > 0}
			<Segmented
				bind:value={mode}
				label="Which folder"
				items={[
					['new', 'A new folder'],
					['old', 'One from this server']
				]}
				class="justify-self-start"
			/>
		{/if}
		<div class="grid gap-4.5 sm:grid-cols-2">
			{#if mode === 'new' || free.length === 0}
				<FormField
					label="Name"
					forId="folder-name"
					hint="Small letters, digits and dashes."
				>
					<Input
						id="folder-name"
						bind:value={name}
						autocomplete="off"
						autocapitalize="off"
						spellcheck={false}
						required
					/>
				</FormField>
			{:else}
				<FormField label="Folder" forId="folder-old">
					<SelectMenu
						id="folder-old"
						label="Folder"
						bind:value={() => existing, (v) => (chosen = v)}
						items={free.map((v) => [v.id, `${v.name}, ${bytes(v.size_bytes)}`])}
					/>
				</FormField>
			{/if}
			<FormField
				label="Place inside the app"
				forId="folder-mount"
				hint="For example /data."
			>
				<Input
					id="folder-mount"
					bind:value={mount}
					class="font-mono text-xs"
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
					required
				/>
			</FormField>
		</div>
		{#if mode === 'new' || free.length === 0}
			<FormField label="What is in it (optional)" forId="folder-what">
				<Input
					id="folder-what"
					bind:value={what}
					maxlength={60}
					autocomplete="off"
				/>
			</FormField>
		{/if}
		<CheckLine
			bind:checked={readOnly}
			id="folder-read-only"
			title="The app only reads here"
			text="You can still add files to it."
		/>
		<Button
			type="submit"
			variant="secondary"
			class="justify-self-start"
			disabled={busy}
		>
			Keep this folder
		</Button>
	</form>

	<section>
		<h3 class="font-semibold">All folders on this server</h3>
		<p class="text-sm text-muted-foreground">
			One can be deleted when no app or database uses it.
		</p>
		<ul>
			{#each all as v (v.id)}
				<li
					class="flex flex-wrap items-center gap-3 border-b border-border py-3"
				>
					<p class="min-w-0 flex-1 basis-60">
						<b class="font-semibold wrap-anywhere">{v.name}</b>
						<span class="block text-sm wrap-anywhere text-muted-foreground">
							{bytes(v.size_bytes)}, {v.app_name
								? `used by ${v.app_name}`
								: v.database_name
									? `data of ${v.database_name}`
									: 'not used'}
						</span>
					</p>
					{#if !v.app_id && !v.database_name}
						<Button
							variant="destructive"
							size="sm"
							aria-label={`Delete ${v.name}`}
							onclick={() => {
								deleting = v
								error = null
								deleteOpen = true
							}}
						>
							Delete
						</Button>
					{/if}
				</li>
			{/each}
		</ul>
		<form
			class="mt-4.5 flex max-w-2xl flex-wrap items-end gap-3"
			onsubmit={async (e) => {
				e.preventDefault()
				if (
					await run(() => createVolume({ name: loose.trim() }), 'Folder made.')
				)
					loose = ''
			}}
		>
			<FormField
				label="Make a folder for later"
				forId="folder-loose"
				class="min-w-0 flex-1 basis-60"
			>
				<Input
					id="folder-loose"
					bind:value={loose}
					autocomplete="off"
					autocapitalize="off"
					spellcheck={false}
					required
				/>
			</FormField>
			<Button type="submit" variant="secondary" disabled={busy}>Make it</Button>
		</form>
	</section>
</div>

<Dialog.Root bind:open={editOpen}>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>What is in {editing?.volume_name}?</Dialog.Title>
			<Dialog.Description>
				A few words that help you recognise it later.
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={describe} class="grid gap-4.5">
			<FormField label="What is in it (optional)" forId="folder-text">
				<Input
					id="folder-text"
					bind:value={text}
					maxlength={60}
					autocomplete="off"
				/>
			</FormField>
			{#if error}
				<p role="alert" class="rounded-lg bg-err-bg px-4 py-3 text-err">
					{error}
				</p>
			{/if}
			<Dialog.Footer>
				<Button variant="secondary" onclick={() => (editOpen = false)}>
					Cancel
				</Button>
				<Button type="submit" disabled={busy}>Save</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog
	bind:open={deleteOpen}
	title={`Delete the folder ${deleting?.name ?? ''}?`}
	description="Everything in it is deleted for good. You cannot undo this."
	confirmLabel="Delete folder"
	confirmText={deleting?.name}
	destructive
	loading={busy}
	{error}
	onConfirm={remove}
/>
