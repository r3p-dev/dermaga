<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		linkDatabase,
		listAppDatabases,
		listDatabases,
		redeploy,
		unlinkDatabase
	} from '#lib/api.js'
	import type { AppDatabaseLink, DatabaseSummary } from '#lib/types/api.js'
	import { Link2, Unlink } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import FormField from '../molecules/FormField.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'

	let { appId, envKeys }: { appId: string; envKeys: string } = $props()

	let links = $state<AppDatabaseLink[]>([])
	let databases = $state<DatabaseSummary[]>([])
	let selected = $state('')
	let loading = $state(true)
	let busy = $state(false)
	let error = $state<string | null>(null)
	let changed = $state(false)

	async function run(work: () => Promise<void>) {
		error = null
		busy = true
		try {
			await work()
		} catch (err) {
			error = err instanceof Error ? err.message : 'The change failed'
		} finally {
			busy = false
		}
	}

	$effect(() => {
		const id = appId
		void envKeys // the app's own variables decide which linked ones are shadowed
		Promise.all([listAppDatabases(id), listDatabases()])
			.then(([linked, all]) => {
				links = linked.databases
				databases = all.databases
				selected ||= all.databases[0]?.id ?? ''
			})
			.catch((err) => {
				error =
					err instanceof Error ? err.message : 'Failed to load the databases'
			})
			.finally(() => (loading = false))
	})

	const link = () =>
		run(async () => {
			links = (await linkDatabase(appId, selected)).databases
			changed = true
		})

	const unlink = (databaseId: string) =>
		run(async () => {
			links = (await unlinkDatabase(appId, databaseId)).databases
			changed = true
		})

	const deployNow = () =>
		run(async () => {
			const res = await redeploy(appId)
			if (!res.ok || !res.data)
				throw new Error(
					(res.fields && Object.values(res.fields)[0]) ||
						res.error ||
						'Failed to start the deploy'
				)
			goto(`/deployments/${encodeURIComponent(res.data.id)}`)
		})
</script>

<section
	class="space-y-4 rounded-xl border border-border bg-card p-5 shadow-(--shadow-panel)"
>
	<div>
		<h2 class="text-sm font-semibold text-foreground">Linked database</h2>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			Adds the connection variables to this app at runtime, never to its build.
		</p>
	</div>

	{#if error}
		<div
			role="alert"
			class="rounded-lg border border-err/25 bg-err-bg px-3 py-2 text-xs wrap-anywhere text-err"
		>
			{error}
		</div>
	{/if}
	{#if changed}
		<div
			role="status"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-warn/30 bg-warn-bg px-3 py-2 text-xs text-warn"
		>
			<span>
				The running release keeps its variables until the next deploy.
			</span>
			<Button size="sm" disabled={busy} onclick={deployNow}>
				Redeploy now
			</Button>
		</div>
	{/if}

	{#if loading}
		<p class="text-[13px] text-muted-foreground">Loading databases…</p>
	{:else if links.length > 0}
		{#each links as l (l.database_id)}
			<div class="space-y-3">
				<div class="flex flex-wrap items-center justify-between gap-3">
					<a
						href={`/databases/${l.database_id}`}
						class="text-[13px] font-medium text-accent-text hover:underline"
					>
						{l.database_name}
						<span class="font-normal text-muted-foreground">
							· PostgreSQL {l.version}
						</span>
					</a>
					<Button
						variant="outline"
						size="sm"
						class="gap-1.5"
						disabled={busy}
						aria-label={`Unlink ${l.database_name}`}
						onclick={() => unlink(l.database_id)}
					>
						<Unlink class="size-3.5" />
						<span>Unlink</span>
					</Button>
				</div>
				<ul class="rounded-lg border border-border">
					{#each l.vars as v (v.name)}
						<li
							class="flex items-center justify-between gap-3 border-b border-border px-3 py-2 font-mono text-xs text-foreground last:border-b-0"
						>
							<span>{v.name}</span>
							{#if v.shadowed}
								<StatusBadge
									label="Shadowed by your own variable"
									tone="warn"
									class="font-sans"
								/>
							{/if}
						</li>
					{/each}
				</ul>
			</div>
		{/each}
	{:else if databases.length === 0}
		<p class="text-[13px] text-muted-foreground">
			No databases on this server yet. Create one from a project's page.
		</p>
	{:else}
		<form
			onsubmit={(e) => {
				e.preventDefault()
				link()
			}}
			class="flex flex-wrap items-end gap-3"
		>
			<FormField label="Database" forId="link-database" class="min-w-56 flex-1">
				<select
					id="link-database"
					bind:value={selected}
					class="h-9 w-full rounded-md border border-input bg-card px-3 text-[13px] text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
				>
					{#each databases as db (db.id)}
						<option value={db.id}>{db.name} ({db.project_name})</option>
					{/each}
				</select>
			</FormField>
			<Button type="submit" size="sm" class="gap-1.5" disabled={busy}>
				<Link2 class="size-3.5" />
				<span>Link database</span>
			</Button>
		</form>
	{/if}
</section>
