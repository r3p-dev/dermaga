<script lang="ts">
	import { goto } from '$app/navigation'
	import { createDatabase, getDatabaseOptions } from '#lib/api.js'
	import type { DatabaseOptionsResponse } from '#lib/types/api.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import FormField from '../molecules/FormField.svelte'

	let {
		open = $bindable(false),
		projectId
	}: {
		open: boolean
		projectId: string
	} = $props()

	const CUSTOM = 'custom'

	let options = $state<DatabaseOptionsResponse | null>(null)
	let version = $state('')
	let imageRef = $state('')
	let name = $state('')
	let databaseName = $state('')
	let username = $state('')
	let submitting = $state(false)
	let error = $state<string | null>(null)
	let fields = $state<Record<string, string>>({})

	$effect(() => {
		if (!open || options) return
		getDatabaseOptions()
			.then((o) => {
				options = o
				version = o.default_version
			})
			.catch((err) => {
				error =
					err instanceof Error ? err.message : 'Failed to load the versions'
			})
	})

	async function submit(e: SubmitEvent) {
		e.preventDefault()
		submitting = true
		error = null
		fields = {}
		try {
			const res = await createDatabase({
				project_id: projectId,
				name: name.trim(),
				...(version === CUSTOM ? { image_ref: imageRef.trim() } : { version }),
				database_name: databaseName.trim(),
				username: username.trim()
			})
			if (res.ok) {
				open = false
				goto(`/databases/${res.data.id}`)
				return
			}
			fields = res.fields ?? {}
			if (!res.fields) error = res.error
			else if (fields.project_id) error = fields.project_id
		} catch {
			error = 'The panel did not answer. Check your connection and try again.'
		} finally {
			submitting = false
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="rounded-2xl border-border bg-card sm:max-w-[460px]">
		<Dialog.Header>
			<Dialog.Title class="text-base font-semibold text-foreground">
				New database
			</Dialog.Title>
			<Dialog.Description class="text-[13px] text-fg2">
				A PostgreSQL server of its own, reachable only by apps on this server.
				dermaga generates the password.
			</Dialog.Description>
		</Dialog.Header>

		<form onsubmit={submit} class="space-y-4">
			{#if error}
				<div
					role="alert"
					class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
				>
					{error}
				</div>
			{/if}
			<FormField
				label="Name"
				forId="db-name"
				hint={`Lowercase letters, digits and dashes${options ? `, at most ${options.max_name_length} characters` : ''}. It cannot be changed later.`}
				error={fields.name}
				required
			>
				<Input
					id="db-name"
					bind:value={name}
					autocomplete="off"
					aria-invalid={fields.name ? 'true' : undefined}
					class="font-mono text-[13px]"
					required
				/>
			</FormField>
			<FormField label="Version" forId="db-version" error={fields.version}>
				<select
					id="db-version"
					bind:value={version}
					disabled={!options}
					class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
				>
					{#each options?.versions ?? [] as v (v)}
						<option value={v}>PostgreSQL {v}</option>
					{/each}
					<option value={CUSTOM}>Custom image (PostGIS, pgvector…)</option>
				</select>
			</FormField>
			{#if version === CUSTOM}
				<FormField
					label="Image"
					forId="db-image"
					hint="A public image built on the official PostgreSQL image, with a tag, for example postgis/postgis:18-3.6."
					error={fields.image_ref}
					required
				>
					<Input
						id="db-image"
						bind:value={imageRef}
						autocomplete="off"
						aria-invalid={fields.image_ref ? 'true' : undefined}
						class="font-mono text-[13px]"
						required
					/>
				</FormField>
			{/if}
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<FormField
					label="Database name (optional)"
					forId="db-database"
					error={fields.database_name}
				>
					<Input
						id="db-database"
						bind:value={databaseName}
						placeholder="app"
						autocomplete="off"
						class="font-mono text-[13px]"
					/>
				</FormField>
				<FormField
					label="Username (optional)"
					forId="db-username"
					error={fields.username}
				>
					<Input
						id="db-username"
						bind:value={username}
						placeholder="dermaga"
						autocomplete="off"
						class="font-mono text-[13px]"
					/>
				</FormField>
			</div>
			<Dialog.Footer class="gap-2">
				<Button
					type="button"
					variant="ghost"
					onclick={() => (open = false)}
					disabled={submitting}
				>
					Cancel
				</Button>
				<Button type="submit" disabled={submitting || !options || !name.trim()}>
					{submitting ? 'Checking the image…' : 'Create database'}
				</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
