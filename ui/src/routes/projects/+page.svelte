<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { onMount } from 'svelte'
	import { listProjectsPage } from '#lib/api.js'
	import { projectBadge, projectContains } from '#lib/home.js'
	import { loadApps, shell } from '#lib/shell.svelte.js'
	import type { ProjectSummary } from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import DateCell from '#lib/components/atoms/DateCell.svelte'
	import LetterTile from '#lib/components/atoms/LetterTile.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import OfflineNotice from '#lib/components/molecules/OfflineNotice.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import NewProjectDialog from '#lib/components/organisms/NewProjectDialog.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	const LIMIT = 25

	let projects = $state<ProjectSummary[]>([])
	let total = $state(0)
	let offset = $state(0)
	let loadedAt = $state<number | null>(null)
	let offline = $state(false)
	let createOpen = $state(false)

	async function load(next = offset) {
		try {
			const [page] = await Promise.all([
				listProjectsPage(LIMIT, next),
				loadApps()
			])
			projects = page.projects
			total = page.total
			offset = next
			loadedAt = Date.now()
			offline = false
		} catch {
			offline = true
		}
	}

	onMount(() => {
		load()
	})

	const ownApps = (id: string) => shell.apps.filter((a) => a.project_id === id)

	// The newest thing that happened to the project itself or to one of its apps.
	function lastChange(project: ProjectSummary): string | null {
		const dates = ownApps(project.id).map(
			(a) =>
				a.last_deployment?.finished_at ||
				a.last_deployment?.started_at ||
				a.created_at
		)
		if (!project.is_default) dates.push(project.updated_at)
		return dates.sort((a, b) => Date.parse(b) - Date.parse(a))[0] ?? null
	}
</script>

<svelte:head>
	<title>Projects &bull; dermaga</title>
</svelte:head>

{#snippet none(text: string)}
	<span class="text-sm text-muted-foreground">{text}</span>
{/snippet}

<PageHeader
	title="Projects"
	subtitle="Each project keeps the parts of one app together."
	subtitleOnPhone={false}
>
	{#snippet actions()}
		<Button
			class="max-sm:-my-0.75 max-sm:px-3.5"
			onclick={() => (createOpen = true)}
		>
			<Icon name="plus" />
			<span class="max-sm:hidden">New project</span>
			<span class="sm:hidden">New</span>
		</Button>
	{/snippet}
</PageHeader>

{#if offline}
	<div class="mt-6">
		<OfflineNotice since={loadedAt} onRetry={() => load()} />
	</div>
{/if}

{#if loadedAt === null}
	{#if !offline}
		<div role="status" class="mt-7 space-y-3">
			<span class="sr-only">Loading…</span>
			{#each [1, 2, 3] as n (n)}<Skeleton class="h-19 rounded-lg" />{/each}
		</div>
	{/if}
{:else}
	<section aria-label="Projects list" class="mt-2.5 sm:mt-7">
		<Table.Root>
			<Table.Header class="max-sm:sr-only">
				<Table.Row>
					<Table.Head>Project</Table.Head>
					<Table.Head class="max-xl:hidden">Contains</Table.Head>
					<Table.Head class="max-lg:hidden">Address</Table.Head>
					<Table.Head class="max-lg:hidden">Last change</Table.Head>
					<Table.Head class="pr-0">
						<span class="sr-only">Status</span>
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each projects as project (project.id)}
					{@const badge = projectBadge(project, shell.apps)}
					{@const address = ownApps(project.id).find((a) => a.primary_domain)}
					{@const changed = lastChange(project)}
					<Table.Row>
						<Table.Cell>
							<!-- The link covers the whole cell, its name is only the name of the project. -->
							<div class="relative flex items-center gap-3.5 sm:gap-4">
								<LetterTile
									name={project.name}
									color={project.color}
									class="size-12 rounded-lg text-[20px]"
								/>
								<div class="min-w-0">
									<a
										href={`/projects/${project.id}`}
										class="group block text-[17px] leading-normal font-bold wrap-anywhere outline-none sm:text-lg"
									>
										{project.name}
										<span
											aria-hidden="true"
											class="absolute -inset-1.5 rounded-lg outline-ring group-focus-visible:outline-3"
										></span>
									</a>
									<span
										class="block text-sm/6 wrap-anywhere text-muted-foreground max-sm:hidden"
									>
										{project.description ||
											(project.is_default ? 'Apps without a project' : '')}
									</span>
									<span class="block text-sm/6 text-muted-foreground xl:hidden">
										{projectContains(project)}
									</span>
								</div>
							</div>
						</Table.Cell>
						<Table.Cell class="max-xl:hidden">
							{#if project.app_count + project.database_count > 0}
								{projectContains(project)}
							{:else}
								{@render none('Empty')}
							{/if}
						</Table.Cell>
						<Table.Cell class="max-lg:hidden">
							{#if address}
								<a
									href={`/apps/${address.id}/domains`}
									class="rounded-sm wrap-anywhere text-accent-text hover:underline"
								>
									{address.primary_domain}
								</a>
							{:else}
								{@render none('None')}
							{/if}
						</Table.Cell>
						<Table.Cell class="max-lg:hidden">
							{#if changed}
								<DateCell value={changed} />
							{:else}
								{@render none('Never')}
							{/if}
						</Table.Cell>
						<Table.Cell class="pr-0 text-right lg:text-left">
							{#if badge}<StatusBadge {...badge} />{/if}
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<div class={total <= LIMIT ? 'max-sm:hidden' : ''}>
			<TablePagination
				{total}
				limit={LIMIT}
				{offset}
				noun={['project', 'projects']}
				onPageChange={load}
			/>
		</div>
	</section>
{/if}

<NewProjectDialog bind:open={createOpen} />
