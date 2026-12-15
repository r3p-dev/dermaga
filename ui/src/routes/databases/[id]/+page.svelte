<script lang="ts">
	import { getContext } from 'svelte'
	import type { DatabaseServiceDetail } from '#lib/mocks/databases.js'
	import CopyValue from '#lib/components/atoms/CopyValue.svelte'
	import KeyValueRow from '#lib/components/molecules/KeyValueRow.svelte'
	import StatMetric from '#lib/components/molecules/StatMetric.svelte'

	const ctx = getContext<{ readonly db: DatabaseServiceDetail }>('databaseWorkspace')
	let db = $derived(ctx.db)
</script>

<div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
	<div class="space-y-6 lg:col-span-2">
		<section class="space-y-3 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)">
			<h2 class="text-sm font-semibold text-foreground">Connection</h2>
			<p class="text-xs text-muted-foreground">
				Reachable from any service in the same project over the private network.
			</p>
			<CopyValue value={db.connectionString} masked class="w-full justify-between" />
			<div class="pt-2">
				<KeyValueRow label="Host" value={db.host} mono />
				<KeyValueRow label="Port" value={String(db.port)} mono />
				<KeyValueRow label="Database" value={db.database} mono />
				<KeyValueRow label="Username" value={db.username} mono />
			</div>
		</section>

		<section class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)">
			<h2 class="mb-3 text-sm font-semibold text-foreground">Linked services</h2>
			<div class="divide-y divide-border">
				{#each db.linkedServices as svc (svc.id)}
					<div class="flex items-center justify-between py-2.5 text-[13px]">
						<a href={`/apps/${svc.id}`} class="font-medium text-foreground hover:underline">
							{svc.name}
						</a>
						<span class="font-mono text-xs text-muted-foreground">{svc.envVar}</span>
					</div>
				{/each}
			</div>
		</section>
	</div>

	<div class="space-y-6">
		<StatMetric
			label="Storage"
			value={`${db.storageUsedGb} GB`}
			detail={`of ${db.storageLimitGb} GB`}
			percent={Math.round((db.storageUsedGb / db.storageLimitGb) * 100)}
		/>

		<section class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)">
			<h2 class="mb-2 text-sm font-semibold text-foreground">Image</h2>
			<KeyValueRow label="Engine" value={db.engine} />
			<KeyValueRow label="Container image" value={db.image} mono />
			<KeyValueRow label="Memory limit" value={db.memoryLimit} mono />
		</section>
	</div>
</div>
