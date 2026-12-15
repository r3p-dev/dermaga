<script lang="ts">
	import { goto } from '$app/navigation'
	import { page } from '$app/state'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'
	import { MOCK_PROJECTS } from '#lib/mocks/projects.js'

	let projectId = $derived(page.params.id ?? 'default')
	let current = $derived(MOCK_PROJECTS.find((p) => p.id === projectId))

	let name = $state('')
	let description = $state('')
	let environment = $state('production')
	let deleteOpen = $state(false)
	let saved = $state(false)

	$effect(() => {
		name = current?.name ?? projectId
		description = current?.description ?? ''
		environment = current?.environment ?? 'production'
	})

	function handleSave(e: SubmitEvent) {
		e.preventDefault()
		saved = true
		setTimeout(() => {
			saved = false
		}, 1800)
	}
</script>

<div class="max-w-2xl space-y-6">
	<form
		onsubmit={handleSave}
		class="space-y-4 rounded-xl border border-border bg-card p-6 shadow-(--shadow-panel)"
	>
		<h2 class="text-sm font-semibold text-foreground">General</h2>

		<FormField label="Project name" forId="proj-name" required>
			<Input id="proj-name" bind:value={name} class="font-mono text-[13px]" />
		</FormField>

		<FormField label="Description" forId="proj-desc">
			<Input id="proj-desc" bind:value={description} class="text-[13px]" />
		</FormField>

		<FormField
			label="Environment label"
			forId="proj-env"
			hint="Displayed as a quiet label in the project header."
		>
			<Input id="proj-env" bind:value={environment} class="font-mono text-[13px]" />
		</FormField>

		<div class="flex items-center justify-end gap-2 pt-2">
			{#if saved}
				<span class="text-xs text-ok">Saved</span>
			{/if}
			<Button type="submit" size="sm">Save changes</Button>
		</div>
	</form>

	<div class="rounded-xl border border-err/30 bg-card p-6 shadow-(--shadow-panel)">
		<h2 class="text-sm font-semibold text-err">Danger zone</h2>
		<p class="mt-1 text-[13px] text-fg2">
			Deleting a project removes its grouping. Services must be deleted individually first.
		</p>
		<div class="mt-4">
			<Button variant="destructive" size="sm" onclick={() => (deleteOpen = true)}>
				Delete project
			</Button>
		</div>
	</div>
</div>

<ConfirmDialog
	bind:open={deleteOpen}
	title={`Delete project ${projectId}?`}
	description="This removes the project workspace from your panel."
	confirmLabel="Delete project"
	confirmText={projectId}
	destructive
	onConfirm={() => {
		deleteOpen = false
		goto('/')
	}}
/>
