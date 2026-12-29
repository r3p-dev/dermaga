<script lang="ts">
	import { linkDatabase, unlinkDatabase } from '#lib/api.js'
	import type {
		AppDatabaseLink,
		AppDetailResponse,
		DatabaseSummary
	} from '#lib/types/api.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import FormField from '#lib/components/molecules/FormField.svelte'
	import SelectMenu from '#lib/components/molecules/SelectMenu.svelte'

	let {
		app,
		links = $bindable(),
		databases
	}: {
		app: AppDetailResponse
		links: AppDatabaseLink[]
		databases: DatabaseSummary[]
	} = $props()

	let free = $derived(
		databases.filter((d) => !links.some((l) => l.database_id === d.id))
	)
	let selected = $state('')
	let busy = $state(false)
	let error = $state<string | null>(null)
	let changed = $state(false)

	async function run(work: () => Promise<{ databases: AppDatabaseLink[] }>) {
		error = null
		busy = true
		try {
			links = (await work()).databases
			changed = true
		} catch (err) {
			error = err instanceof Error ? err.message : 'Nothing was changed.'
		} finally {
			busy = false
		}
	}
</script>

<div class="max-w-xl">
	<h3 class="font-semibold">Connected databases</h3>
	{#each links as l (l.database_id)}
		{@const names = l.vars.map((v) => v.name)}
		{@const own = l.vars.filter((v) => v.shadowed).map((v) => v.name)}
		<div class="flex flex-wrap items-center gap-3 border-b border-border py-3">
			<div class="min-w-0 flex-1 basis-60">
				<b class="font-semibold wrap-anywhere">{l.database_name}</b>
				<p class="text-sm wrap-anywhere text-muted-foreground">
					Gives {app.name}
					{names.join(', ')}.
					{#if own.length > 0}
						Your own value is used for {own.join(', ')}.
					{/if}
				</p>
			</div>
			<Button
				variant="secondary"
				size="sm"
				disabled={busy}
				aria-label={`Disconnect ${l.database_name}`}
				onclick={() => run(() => unlinkDatabase(app.id, l.database_id))}
			>
				Disconnect
			</Button>
		</div>
	{:else}
		<p class="text-fg2">{app.name} is not connected to a database.</p>
	{/each}
	{#if links.length === 0 && free.length > 0}
		{@const value = selected || free[0].id}
		<form
			class="mt-4 flex flex-wrap items-end gap-3"
			onsubmit={(e) => {
				e.preventDefault()
				run(() => linkDatabase(app.id, value))
			}}
		>
			<FormField
				label="Database"
				forId="connect-database"
				class="min-w-0 flex-1 basis-60"
			>
				<SelectMenu
					id="connect-database"
					label="Database"
					bind:value={() => value, (v) => (selected = v)}
					items={free.map((d) => [d.id, `${d.name} in ${d.project_name}`])}
				/>
			</FormField>
			<Button type="submit" variant="secondary" disabled={busy}>Connect</Button>
		</form>
	{/if}
	{#if changed}
		<p role="status" class="mt-3 text-sm text-muted-foreground">
			{app.name} uses this from its next version. Press “Save and use now” to start
			one.
		</p>
	{/if}
	{#if error}
		<p role="alert" class="mt-3 rounded-lg bg-err-bg px-4 py-3 text-err">
			{error}
		</p>
	{/if}
</div>
