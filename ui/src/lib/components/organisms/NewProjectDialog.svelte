<script lang="ts">
	import { goto } from '$app/navigation'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../molecules/FormField.svelte'

	let {
		open = $bindable(false),
		onCreate
	}: {
		open: boolean
		onCreate?: (project: { name: string; description: string }) => void
	} = $props()

	let name = $state('')
	let description = $state('')

	let slugValid = $derived(/^[a-z0-9][a-z0-9-]{0,40}$/.test(name.trim()))

	$effect(() => {
		if (!open) {
			name = ''
			description = ''
		}
	})

	function handleSubmit(e: SubmitEvent) {
		e.preventDefault()
		if (!slugValid) return
		const trimmedName = name.trim()
		onCreate?.({
			name: trimmedName,
			description: description.trim()
		})
		open = false
		goto(`/projects/${encodeURIComponent(trimmedName)}`)
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[460px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				New project
			</Dialog.Title>
			<Dialog.Description class="text-[13px] text-fg2">
				Group related apps, workers, and databases under one project.
			</Dialog.Description>
		</Dialog.Header>

		<form onsubmit={handleSubmit} class="space-y-4 pt-1">
			<FormField
				label="Project name"
				forId="new-project-name"
				hint="Lowercase letters, digits, and dashes."
				required
			>
				<Input
					id="new-project-name"
					bind:value={name}
					placeholder="my-app"
					class="font-mono text-[13px]"
					required
				/>
			</FormField>

			<FormField
				label="Description"
				forId="new-project-desc"
				hint="Optional short note shown in the projects list."
			>
				<Input
					id="new-project-desc"
					bind:value={description}
					placeholder="API, worker, and Postgres"
					class="text-[13px]"
				/>
			</FormField>

			<Dialog.Footer class="gap-2 pt-2">
				<Button
					type="button"
					variant="ghost"
					onclick={() => (open = false)}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={!slugValid}>
					Create project
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
