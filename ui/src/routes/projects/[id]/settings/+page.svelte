<script lang="ts">
	import { goto } from '$app/navigation'
	import { deleteProject, updateProject } from '#lib/api.js'
	import { projectWorkspace } from '#lib/project.js'
	import { loadProjects } from '#lib/shell.svelte.js'
	import { pushToast } from '#lib/toast.svelte.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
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
				description: description.trim()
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
					? `It still has ${parts} ${parts === 1 ? 'part' : 'parts'}. Move or delete its apps and delete its databases first.`
					: 'It is empty, so no app or database is lost. Its shared variables are deleted too.'}
			</p>
		</div>
		<Button
			variant="destructive"
			size="sm"
			disabled={parts > 0}
			onclick={() => {
				deleteError = null
				deleteOpen = true
			}}
		>
			Delete project
		</Button>
	</section>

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
