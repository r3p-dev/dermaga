<script lang="ts">
	import { page } from '$app/state'
	import { Plus } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Input } from '#lib/components/ui/input/index.js'
	import EnvVarRow from '#lib/components/molecules/EnvVarRow.svelte'

	let projectId = $derived(page.params.id ?? 'default')

	let vars = $state([
		{ name: 'NODE_ENV', value: 'production', secret: false },
		{ name: 'DATABASE_URL', value: 'postgres://umimaclean:secret@db:5432/umimaclean', secret: true },
		{ name: 'SENTRY_DSN', value: 'https://key@sentry.io/12345', secret: true }
	])

	let newKey = $state('')
	let newValue = $state('')

	function addVar(e: SubmitEvent) {
		e.preventDefault()
		const k = newKey.trim().toUpperCase()
		if (!k) return
		vars = [...vars.filter((v) => v.name !== k), { name: k, value: newValue, secret: true }]
		newKey = ''
		newValue = ''
	}
</script>

<div class="space-y-5">
	<div>
		<h2 class="text-sm font-semibold tracking-tight text-foreground">
			Shared variables
		</h2>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Available to every service in <span class="font-medium text-foreground">{projectId}</span>. Service-level variables override these.
		</p>
	</div>

	<form
		onsubmit={addVar}
		class="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-3 shadow-(--shadow-panel)"
	>
		<Input
			bind:value={newKey}
			placeholder="VARIABLE_NAME"
			class="h-8 flex-1 font-mono text-xs sm:max-w-[220px]"
		/>
		<Input
			bind:value={newValue}
			placeholder="Value"
			class="h-8 min-w-[200px] flex-1 font-mono text-xs"
		/>
		<Button type="submit" size="sm" class="h-8 gap-1.5 text-xs" disabled={!newKey.trim()}>
			<Plus class="size-3.5" />
			<span>Add variable</span>
		</Button>
	</form>

	<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
		{#each vars as item (item.name)}
			<EnvVarRow
				name={item.name}
				revealedValue={item.value}
				secret={item.secret}
				source="project"
				onDelete={() => {
					vars = vars.filter((v) => v.name !== item.name)
				}}
			/>
		{:else}
			<div class="px-4 py-8 text-center text-[13px] text-muted-foreground">
				No shared variables configured yet.
			</div>
		{/each}
	</div>
</div>
