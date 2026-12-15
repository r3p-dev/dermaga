<script lang="ts">
	import { goto } from '$app/navigation'
	import { getContext } from 'svelte'
	import type { DatabaseServiceDetail } from '#lib/mocks/databases.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import ConfirmDialog from '#lib/components/molecules/ConfirmDialog.svelte'

	const ctx = getContext<{ readonly db: DatabaseServiceDetail }>('databaseWorkspace')
	let db = $derived(ctx.db)

	let image = $state('')
	let memoryLimit = $state('')
	let cpuLimit = $state('')
	let deleteOpen = $state(false)
	let saved = $state(false)

	$effect(() => {
		image = db.image
		memoryLimit = db.memoryLimit
		cpuLimit = db.cpuLimit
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
		<h2 class="text-sm font-semibold text-foreground">Version and image</h2>
		<FormField label="Container image" forId="db-adv-image">
			<Input id="db-adv-image" bind:value={image} class="font-mono text-[13px]" />
		</FormField>

		<div class="grid grid-cols-1 gap-4 pt-2 sm:grid-cols-2">
			<FormField label="Memory limit" forId="db-adv-mem">
				<Input id="db-adv-mem" bind:value={memoryLimit} class="font-mono text-[13px]" />
			</FormField>
			<FormField label="CPU limit" forId="db-adv-cpu">
				<Input id="db-adv-cpu" bind:value={cpuLimit} class="font-mono text-[13px]" />
			</FormField>
		</div>

		<div class="flex items-center justify-end gap-2 border-t border-border pt-4">
			{#if saved}
				<span class="text-xs text-ok">Saved</span>
			{/if}
			<Button type="submit" size="sm">Save changes</Button>
		</div>
	</form>

	<section class="rounded-xl border border-err/30 bg-card p-6 shadow-(--shadow-panel)">
		<h2 class="text-sm font-semibold text-err">Danger zone</h2>
		<p class="mt-1 text-[13px] text-fg2">
			Deleting <span class="font-mono font-medium text-foreground">{db.name}</span> permanently destroys its data volume.
		</p>
		<div class="mt-4">
			<Button variant="destructive" size="sm" onclick={() => (deleteOpen = true)}>
				Delete service
			</Button>
		</div>
	</section>
</div>

<ConfirmDialog
	bind:open={deleteOpen}
	title={`Delete service ${db.name}?`}
	description="All data stored in this database volume will be permanently deleted."
	confirmLabel="Delete service"
	confirmText={db.name}
	destructive
	onConfirm={() => {
		deleteOpen = false
		goto('/')
	}}
/>
