<script lang="ts">
	import { goto } from '$app/navigation'
	import { createProject } from '#lib/api.js'
	import { loadProjects } from '#lib/shell.svelte.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../molecules/FormField.svelte'

	let { open = $bindable(false) }: { open: boolean } = $props()

	let name = $state('')
	let description = $state('')
	let creating = $state(false)
	let error = $state<string | null>(null)

	async function create(e: SubmitEvent) {
		e.preventDefault()
		if (!name.trim() || creating) return
		creating = true
		error = null
		try {
			const project = await createProject({
				name: name.trim(),
				description: description.trim()
			})
			loadProjects().catch(() => {})
			open = false
			name = description = ''
			await goto(`/projects/${project.id}`)
		} catch (err) {
			error =
				err instanceof Error ? err.message : 'The project was not created.'
		} finally {
			creating = false
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content>
		<Dialog.Header>
			<Dialog.Title>New project</Dialog.Title>
			<Dialog.Description>
				A project keeps the parts of one app together, such as the website and
				its database.
			</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={create} class="grid gap-4.5">
			<FormField
				label="Name"
				forId="new-project-name"
				hint="Small letters, digits and dashes."
				error={error ?? undefined}
			>
				<Input
					id="new-project-name"
					bind:value={name}
					maxlength={64}
					autocomplete="off"
					required
				/>
			</FormField>
			<FormField label="Description (optional)" forId="new-project-desc">
				<Input
					id="new-project-desc"
					bind:value={description}
					maxlength={256}
					autocomplete="off"
				/>
			</FormField>
			<Dialog.Footer>
				<Button
					variant="secondary"
					onclick={() => (open = false)}
					disabled={creating}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={creating || !name.trim()}>
					{creating ? 'Creating…' : 'Create project'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
