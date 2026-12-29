<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { databaseStatus } from '#lib/database.js'
	import { appBadge, imageName, whatItDoes } from '#lib/home.js'
	import { projectWorkspace } from '#lib/project.js'
	import type { AppSummary } from '#lib/types/api.js'
	import ServiceIcon from '#lib/components/atoms/ServiceIcon.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import ProjectMap from '#lib/components/organisms/ProjectMap.svelte'

	const workspace = projectWorkspace()
	let apps = $derived(workspace.detail.apps)
	let databases = $derived(workspace.detail.databases)

	function madeWith(app: AppSummary): string {
		if (app.source_type === 'image')
			return `, ${imageName(app.image_ref ?? '')}`
		return `. Code from ${app.repo_full_name}`
	}
</script>

{#snippet part(
	href: string,
	name: string,
	text: string,
	extra: string,
	kind: 'website' | 'private' | 'database',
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
			<ServiceIcon {kind} class="max-lg:size-11.5 max-lg:rounded-md" />
			<span class="block min-w-0 lg:flex-1">
				<b
					class="block text-lg font-bold wrap-anywhere max-lg:mt-4 max-lg:text-[19px]/[1.5]"
				>
					{name}
				</b>
				<span
					class="block wrap-anywhere max-lg:text-fg2 lg:text-sm lg:text-muted-foreground"
				>
					{text}<span class="max-lg:hidden">{extra}</span>
				</span>
			</span>
			<span
				class={[
					'block text-sm wrap-anywhere text-muted-foreground max-lg:leading-6 lg:max-w-60',
					address && 'lg:text-base lg:text-accent-text'
				]}
			>
				{address ?? 'Private'}
			</span>
			<StatusBadge
				{...badge}
				class="max-lg:absolute max-lg:top-7.25 max-lg:right-5"
			/>
		</a>
	</li>
{/snippet}

<div
	class="mt-6.5 grid grid-cols-1 gap-7 lg:mt-5.5 xl:grid-cols-[minmax(0,1fr)_340px] xl:gap-12"
>
	<div>
		<ul class="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-1 lg:gap-0">
			{#each apps as app (app.id)}
				{@render part(
					`/apps/${app.id}`,
					app.name,
					whatItDoes(app),
					madeWith(app),
					app.internal_only ? 'private' : 'website',
					app.internal_only ? null : app.primary_domain || 'No address',
					appBadge(app)
				)}
			{/each}
			{#each databases as db (db.id)}
				{@render part(
					`/databases/${db.id}`,
					db.name,
					`Database, PostgreSQL ${db.version}`,
					'',
					'database',
					null,
					databaseStatus(db)
				)}
			{/each}
		</ul>
		{#if databases.length > 0 || apps.some((a) => a.internal_only)}
			<div
				class="mt-4 flex items-center gap-4 rounded-[16px] bg-secondary px-5 py-4 max-lg:hidden"
			>
				<Icon name="lock" class="size-6 shrink-0 text-accent-text" />
				<p class="text-fg2">
					<b class="font-semibold text-foreground">Private</b> means only the other
					parts of this project can reach it. Visitors cannot.
				</p>
			</div>
		{/if}
	</div>
	<ProjectMap {apps} {databases} links={workspace.detail.links} />
</div>
