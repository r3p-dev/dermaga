<script lang="ts">
	import { databaseWorkspace, formatBytes } from '#lib/database.js'
	import CopyValue from '#lib/components/atoms/CopyValue.svelte'
	import KeyValueRow from '#lib/components/molecules/KeyValueRow.svelte'

	const ctx = databaseWorkspace()
	let d = $derived(ctx.detail)
	let running = $derived(d?.database.runtime?.state === 'running')
</script>

{#if d}
	{@const db = d.database}
	<div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
		<section
			class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<h2 class="mb-2 text-sm font-semibold text-foreground">Connection</h2>
			<p class="mb-2 text-xs text-muted-foreground">
				Only apps on this server can reach this address. The username, password
				and connection URL are on the Variables tab.
			</p>
			<KeyValueRow label="Host"><CopyValue value={d.host} /></KeyValueRow>
			<KeyValueRow label="Port" value={String(d.port)} mono />
			{#if d.internal_address}
				<KeyValueRow label="Internal address">
					<CopyValue value={d.internal_address} />
				</KeyValueRow>
			{:else if d.alias_problem}
				<div class="pt-2 text-xs text-warn">
					No internal alias: {d.alias_problem}
				</div>
			{/if}
		</section>

		<section
			class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<h2 class="mb-2 text-sm font-semibold text-foreground">Resources</h2>
			<KeyValueRow
				label="CPU usage"
				value={(running && db.runtime?.cpu_percent) || '—'}
				mono
			/>
			<KeyValueRow
				label="Memory"
				value={(running && db.runtime?.memory_usage) || '—'}
				mono
			/>
			<KeyValueRow label="Data volume" value={formatBytes(d.size_bytes)} mono />
			<KeyValueRow
				label="Restarts"
				value={String(db.runtime?.restart_count ?? 0)}
				mono
			/>
		</section>

		<section
			class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<h2 class="mb-2 text-sm font-semibold text-foreground">Details</h2>
			<KeyValueRow label="Engine" value="PostgreSQL" />
			<KeyValueRow label="Version" value={db.version} mono />
			<KeyValueRow
				label="Image source"
				value={db.is_custom_image ? 'Custom image' : 'Official image'}
			/>
			<div class="pt-2.5 text-[13px] text-muted-foreground">
				Image digest
				<div class="mt-1 font-mono text-xs break-all text-foreground">
					{db.image_digest}
				</div>
			</div>
		</section>

		<section
			class="rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
		>
			<h2 class="mb-2 text-sm font-semibold text-foreground">Linked apps</h2>
			{#each d.linked_apps as app (app.id)}
				<a
					href={`/apps/${app.id}/variables`}
					class="block border-b border-border py-2.5 text-[13px] font-medium text-accent-text last:border-b-0 hover:underline"
				>
					{app.name}
				</a>
			{:else}
				<p class="text-[13px] text-muted-foreground">
					No app uses this database yet. Link it from an app's Variables tab.
				</p>
			{/each}
		</section>
	</div>

	{#if !running && db.runtime?.log_tail?.length}
		<section class="mt-6 space-y-2">
			<h2 class="text-sm font-semibold text-foreground">Last log lines</h2>
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<pre
				tabindex="0"
				aria-label="Last log lines"
				class="overflow-x-auto rounded-xl border border-border bg-card p-4 font-mono text-xs text-foreground">{db.runtime.log_tail.join(
					'\n'
				)}</pre>
		</section>
	{/if}
{/if}
