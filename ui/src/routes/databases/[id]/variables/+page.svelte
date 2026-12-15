<script lang="ts">
	import { getContext } from 'svelte'
	import type { DatabaseServiceDetail } from '#lib/mocks/databases.js'
	import EnvVarRow from '#lib/components/molecules/EnvVarRow.svelte'

	const ctx = getContext<{ readonly db: DatabaseServiceDetail }>('databaseWorkspace')
	let db = $derived(ctx.db)
</script>

<div class="space-y-6">
	<section class="space-y-3">
		<div>
			<h2 class="text-sm font-semibold text-foreground">Variables</h2>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				Database credentials and initialization environment.
			</p>
		</div>
		<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
			{#each db.variables as v (v.name)}
				<EnvVarRow name={v.name} revealedValue={v.value} secret={v.secret} source="database" />
			{/each}
		</div>
	</section>

	<section class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)">
		<h2 class="mb-2 text-sm font-semibold text-foreground">Linked services</h2>
		<p class="mb-3 text-xs text-muted-foreground">
			Services receiving <span class="font-mono">DATABASE_URL</span> automatically.
		</p>
		<div class="divide-y divide-border">
			{#each db.linkedServices as svc (svc.id)}
				<div class="flex items-center justify-between py-2 text-[13px]">
					<a href={`/apps/${svc.id}`} class="font-medium text-foreground hover:underline">
						{svc.name}
					</a>
					<span class="font-mono text-xs text-muted-foreground">{svc.envVar}</span>
				</div>
			{/each}
		</div>
	</section>
</div>
