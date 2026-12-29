<script lang="ts">
	import { goto } from '$app/navigation'
	import { deleteProject, updateProject } from '#lib/api.js'
	import { TILE } from '#lib/home.js'
	import { projectWorkspace } from '#lib/project.js'
	import { loadProjects } from '#lib/shell.svelte.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import FormField from '#lib/components/molecules/FormField.svelte'

	const workspace = projectWorkspace()
	let project = $derived(workspace.detail.project)
	let parts = $derived(
		workspace.detail.apps.length + workspace.detail.databases.length
	)

	// svelte-ignore state_referenced_locally
	let name = $state(project.name)
	// svelte-ignore state_referenced_locally
	let description = $state(project.description)
	// svelte-ignore state_referenced_locally
	let color = $state(project.color)
	let saving = $state(false)
	let saveError = $state<string | null>(null)

	let deleteOpen = $state(false)
	let deleting = $state(false)
	let deleteError = $state<string | null>(null)

	async function save(e: SubmitEvent) {
		e.preventDefault()
		if (!name.trim() || saving) return
		saving = true
		saveError = null
		try {
			await updateProject(project.id, {
				name: name.trim(),
				description: description.trim(),
				color
			})
			await workspace.refresh()
			loadProjects().catch(() => {})
			pushToast('Saved', 'ok')
		} catch (err) {
			saveError = err instanceof Error ? err.message : 'Nothing was saved.'
		} finally {
			saving = false
		}
	}

	async function remove() {
		deleting = true
		deleteError = null
		try {
			await deleteProject(project.id, { confirm_name: project.name })
			loadProjects().catch(() => {})
			deleteOpen = false
			await goto('/projects')
		} catch (err) {
			deleteError =
				err instanceof Error ? err.message : 'The project was not deleted.'
		} finally {
			deleting = false
		}
	}
</script>

{#snippet still(
	name: string,
	kind: 'website' | 'private' | 'database',
	href: string,
	action: string
)}
	<li class="flex items-center gap-3 border-b border-border py-2.5">
		<ServiceIcon {kind} size="sm" />
		<b class="min-w-0 flex-1 font-semibold wrap-anywhere">{name}</b>
		<Button variant="link" size="sm" {href} aria-label={`${action} ${name}`}>
			{action}
		</Button>
	</li>
{/snippet}

<form onsubmit={save} class="mt-7 max-w-155 space-y-4.5">
	<FormField label="Name" forId="project-name" error={saveError ?? undefined}>
		<Input
			id="project-name"
			bind:value={name}
			maxlength={64}
			autocomplete="off"
			required
		/>
	</FormField>
	<FormField label="Description" forId="project-desc">
		<Input
			id="project-desc"
			bind:value={description}
			maxlength={256}
			autocomplete="off"
		/>
	</FormField>
	<fieldset>
		<legend class="mb-2 font-semibold">Colour</legend>
		<div class="flex flex-wrap gap-3">
			{#each Object.entries(TILE) as [name, tile] (name)}
				<label
					title={name}
					class={[
						'relative size-11 cursor-pointer rounded-full border-4 border-background has-checked:ring-3 has-checked:ring-primary has-focus-visible:outline-3 has-focus-visible:outline-offset-4 has-focus-visible:outline-ring',
						tile
					]}
				>
					<input
						type="radio"
						name="project-color"
						value={name}
						bind:group={color}
						aria-label={name.charAt(0).toUpperCase() + name.slice(1)}
						class="absolute -inset-1 size-11 cursor-pointer opacity-0"
					/>
				</label>
			{/each}
		</div>
	</fieldset>
	<Button type="submit" class="mt-2" disabled={saving || !name.trim()}>
		{saving ? 'Saving…' : 'Save'}
	</Button>
</form>

{#if !project.is_default}
	<section
		aria-label="Delete project"
		class="mt-12 flex flex-wrap items-end gap-4"
	>
		<div class="min-w-0 flex-1 basis-60">
			<h2 class="text-xl font-bold">Delete this project</h2>
			<p class="mt-0.5 max-w-190 text-fg2">
				{parts > 0
					? `It still has ${parts} ${parts === 1 ? 'part' : 'parts'}. Move them to another project first if you want to keep them.`
					: 'It is empty, so no app or database is lost. Its shared variables are deleted too.'}
			</p>
		</div>
		<Button
			variant="destructive"
			size="sm"
			onclick={() => {
				deleteError = null
				deleteOpen = true
			}}
		>
			Delete project
		</Button>
	</section>

	{#if parts > 0}
		<Dialog.Root bind:open={deleteOpen}>
			<Dialog.Content>
				<Dialog.Header>
					<Dialog.Title>{project.name} still has parts</Dialog.Title>
					<Dialog.Description>
						A project can be deleted when it is empty. Move or delete these
						first:
					</Dialog.Description>
				</Dialog.Header>
				<ul>
					{#each workspace.detail.apps as app (app.id)}
						{@render still(
							app.name,
							app.internal_only ? 'private' : 'website',
							`/apps/${app.id}/advanced`,
							'Move or delete'
						)}
					{/each}
					{#each workspace.detail.databases as db (db.id)}
						{@render still(
							db.name,
							'database',
							`/databases/${db.id}/advanced`,
							'Delete'
						)}
					{/each}
				</ul>
				<p class="text-fg2">
					Download a copy of a database before you delete it. A deleted database
					cannot come back.
				</p>
				<Dialog.Footer>
					<Button variant="secondary" onclick={() => (deleteOpen = false)}>
						Close
					</Button>
				</Dialog.Footer>
			</Dialog.Content>
		</Dialog.Root>
	{:else}
		<ConfirmDialog
			bind:open={deleteOpen}
			title={`Delete project ${project.name}?`}
			description="The project is empty, so no app or database is lost. Its shared variables are deleted with it. You cannot undo this."
			confirmLabel="Delete project"
			destructive
			confirmText={project.name}
			loading={deleting}
			error={deleteError}
			onConfirm={remove}
		/>
	{/if}
{/if}
