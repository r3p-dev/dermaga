<script lang="ts">
	import { FolderKanban, Plus } from '@lucide/svelte'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import ProjectDot from '../atoms/ProjectDot.svelte'
	import ServiceIcon from '../atoms/ServiceIcon.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'
	import EmptyState from '../atoms/EmptyState.svelte'
	import type { ProjectSummary } from '#lib/mocks/projects.js'

	let {
		projects,
		onNewProject
	}: {
		projects: ProjectSummary[]
		onNewProject?: () => void
	} = $props()

	function statusLabel(s: ProjectSummary['status']): string {
		if (s === 'deploying') return 'Deploying'
		if (s === 'failed') return 'Failed'
		if (s === 'stopped') return 'Stopped'
		return 'Running'
	}
</script>

{#if projects.length === 0}
	<EmptyState
		title="No projects yet"
		description="Group your apps, workers, and databases into a project so everything is easy to find."
	>
		{#snippet icon()}
			<FolderKanban class="size-5" />
		{/snippet}
		{#snippet actions()}
			{#if onNewProject}
				<Button onclick={onNewProject}>
					<Plus class="size-4" />
					<span>New project</span>
				</Button>
			{/if}
		{/snippet}
	</EmptyState>
{:else}
	<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
		<Table.Root>
			<Table.Header>
				<Table.Row class="border-border hover:bg-transparent">
					<Table.Head class="h-9 px-4 text-xs font-medium text-muted-foreground">Project</Table.Head>
					<Table.Head class="h-9 px-4 text-xs font-medium text-muted-foreground">Services</Table.Head>
					<Table.Head class="hidden h-9 px-4 text-xs font-medium text-muted-foreground sm:table-cell">Domains</Table.Head>
					<Table.Head class="hidden h-9 px-4 text-xs font-medium text-muted-foreground md:table-cell">Last deploy</Table.Head>
					<Table.Head class="h-9 px-4 text-right text-xs font-medium text-muted-foreground">Status</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each projects as proj (proj.id)}
					<Table.Row class="border-border transition hover:bg-hover">
						<Table.Cell class="px-4 py-3">
							<div class="flex items-start gap-3">
								<ProjectDot color={proj.color} class="mt-1.5" />
								<div class="min-w-0">
									<a
										href={`/projects/${proj.id}`}
										class="font-medium text-foreground hover:text-accent-text hover:underline"
									>
										{proj.name}
									</a>
									{#if proj.description}
										<div class="truncate text-xs text-muted-foreground">
											{proj.description}
										</div>
									{/if}
								</div>
							</div>
						</Table.Cell>

						<Table.Cell class="px-4 py-3">
							<div class="flex items-center gap-1.5">
								{#each proj.services as svc (svc.id)}
									<ServiceIcon kind={svc.kind} size="sm" />
								{/each}
							</div>
						</Table.Cell>

						<Table.Cell class="hidden px-4 py-3 sm:table-cell">
							{#if proj.domains.length > 0}
								<a
									href={`https://${proj.domains[0]}`}
									target="_blank"
									rel="noopener noreferrer"
									class="font-mono text-xs text-accent-text hover:underline"
								>
									{proj.domains[0]}
								</a>
								{#if proj.domains.length > 1}
									<span class="ml-1 text-xs text-muted-foreground">
										+{proj.domains.length - 1}
									</span>
								{/if}
							{:else}
								<span class="text-xs text-muted-foreground">—</span>
							{/if}
						</Table.Cell>

						<Table.Cell class="hidden px-4 py-3 md:table-cell">
							<div class="text-[13px] text-foreground">{proj.lastDeployRelative}</div>
							{#if proj.lastCommit}
								<div class="font-mono text-[11.5px] text-muted-foreground">
									{proj.lastCommit}
								</div>
							{/if}
						</Table.Cell>

						<Table.Cell class="px-4 py-3 text-right">
							<StatusBadge
								label={statusLabel(proj.status)}
								pulse={proj.status === 'deploying'}
							/>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
