<script lang="ts">
	import { retryProjectNetwork } from '#lib/api.js'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import Notice from '#lib/components/molecules/Notice.svelte'
	import TechnicalDetails from '#lib/components/molecules/TechnicalDetails.svelte'
	import { pushToast } from '#lib/toast.svelte.js'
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

	let project = $derived(workspace.detail.project)
	let network = $derived(project.network)
	let asking = $state(false)

	const inProject = (part: string, of: string) =>
		!of ? part : of === project.name ? part : `${part} in ${of}`

	async function lookAgain() {
		asking = true
		try {
			await retryProjectNetwork(project.id)
			await workspace.refresh()
		} catch (err) {
			pushToast(
				err instanceof Error ? err.message : 'No answer from the server.',
				'err'
			)
		} finally {
			asking = false
		}
	}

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

{#if !network.own}
	<Notice
		icon="lock"
		tone={network.checking ? 'muted' : 'warn'}
		title={network.checking
			? `${project.name} is getting its own network.`
			: `Other projects can still reach ${project.name}.`}
		text={network.checking
			? 'This takes about ten minutes. Everything stays online.'
			: network.links.length > 0
				? 'It gets its own network when no part uses another project. Move the parts together, or remove these connections:'
				: 'Giving it its own network did not work, so everything stays as it was.'}
		class="mt-6"
	>
		{#if !network.checking}
			<Button variant="plain" size="sm" onclick={lookAgain} disabled={asking}>
				Try again
			</Button>
			{#if network.links.length > 0}
				<ul class="basis-full pl-10 wrap-anywhere text-fg2">
					{#each network.links as l (l.from_project_id + l.from + l.to_project_id + l.to)}
						<li>
							<b class="font-semibold text-foreground">
								{inProject(l.from, l.from_project)}
							</b>
							uses
							<b class="font-semibold text-foreground">
								{inProject(l.to, l.to_project)}
							</b>: {l.how}
						</li>
					{/each}
				</ul>
			{:else if network.reason}
				<div class="basis-full pl-10">
					<TechnicalDetails
						items={[['What went wrong', network.reason]]}
						class=""
					/>
				</div>
			{/if}
		{/if}
	</Notice>
{/if}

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
