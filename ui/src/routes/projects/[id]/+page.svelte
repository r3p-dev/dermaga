<script lang="ts">
	import { Lock } from '@lucide/svelte'
	import { listAppDatabases } from '#lib/api.js'
	import { databaseStatus } from '#lib/database.js'
	import { appBadge } from '#lib/home.js'
	import { projectWorkspace } from '#lib/project.js'
	import type { AppSummary } from '#lib/types/api.js'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ProjectMap from '#lib/components/organisms/ProjectMap.svelte'

	const workspace = projectWorkspace()
	let apps = $derived(workspace.detail.apps)
	let databases = $derived(workspace.detail.databases)

	// app id → names of the databases it is linked to
	let links = $state<Record<string, string[]>>({})

	// Only the ids matter here: the list itself is loaded again while an app is updating.
	let appIds = $derived(apps.map((a) => a.id).join(','))
	$effect(() => {
		const ids = appIds
		if (!ids || workspace.detail.databases.length === 0) {
			links = {}
			return
		}
		Promise.all(
			ids.split(',').map((id) =>
				listAppDatabases(id)
					.then((r) => [id, r.databases.map((d) => d.database_name)] as const)
					// Without an answer there is no known link to draw.
					.catch(() => [id, []] as const)
			)
		).then((rows) => {
			if (ids === appIds)
				links = Object.fromEntries(rows.map(([id, names]) => [id, [...names]]))
		})
	})

	function what(app: AppSummary): string {
		const source =
			app.source_type === 'image'
				? app.image_ref || 'a ready-made image'
				: `code from ${app.repo_full_name}, ${app.branch}`
		return app.internal_only
			? `App, ${source}`
			: `${app.primary_domain ? 'The website' : 'Website without an address'}, ${source}`
	}
</script>

{#snippet part(
	href: string,
	name: string,
	text: string,
	kind: 'git' | 'docker' | 'database',
	address: string | null,
	badge: {
		label: string
		tone: 'ok' | 'warn' | 'err' | 'muted'
		pulse: boolean
	}
)}
	<li>
		<a
			{href}
			class="relative block rounded-[20px] p-5 hover:bg-hover max-lg:border max-lg:border-border lg:-mx-3.5 lg:flex lg:items-center lg:gap-4.5 lg:rounded-[16px] lg:px-3.5 lg:py-4.5"
		>
			<ServiceIcon {kind} />
			<span class="block min-w-0 lg:flex-1">
				<b class="block text-lg font-bold wrap-anywhere max-lg:mt-4">{name}</b>
				<span class="block text-sm wrap-anywhere text-muted-foreground">
					{text}
				</span>
			</span>
			<span
				class={[
					'block text-sm wrap-anywhere lg:max-w-60 lg:text-base',
					address ? 'text-accent-text' : 'text-muted-foreground'
				]}
			>
				{address ?? 'Private'}
			</span>
			<StatusBadge
				{...badge}
				class="max-lg:absolute max-lg:top-8 max-lg:right-5"
			/>
		</a>
	</li>
{/snippet}

<div
	class="mt-5.5 grid grid-cols-1 gap-7 xl:grid-cols-[minmax(0,1fr)_340px] xl:gap-12"
>
	<div>
		<ul class="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-1 lg:gap-0">
			{#each apps as app (app.id)}
				{@render part(
					`/apps/${app.id}`,
					app.name,
					what(app),
					app.source_type === 'image' ? 'docker' : 'git',
					app.internal_only ? null : app.primary_domain || 'No address',
					appBadge(app)
				)}
			{/each}
			{#each databases as db (db.id)}
				{@render part(
					`/databases/${db.id}`,
					db.name,
					`Database, PostgreSQL ${db.version}`,
					'database',
					null,
					databaseStatus(db)
				)}
			{/each}
		</ul>
		{#if databases.length > 0 || apps.some((a) => a.internal_only)}
			<div
				class="mt-4 flex items-center gap-4 rounded-[16px] bg-secondary px-5 py-4"
			>
				<Lock class="size-6 shrink-0 text-accent-text" />
				<p class="text-fg2">
					<b class="font-semibold text-foreground">Private</b> means only the other
					parts of this project can reach it. Visitors cannot.
				</p>
			</div>
		{/if}
	</div>
	<ProjectMap {apps} {links} />
</div>
