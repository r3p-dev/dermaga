<script lang="ts">
	import { ArrowRight, FolderKanban, Plus } from '@lucide/svelte'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import StatusBadge from '../atoms/StatusBadge.svelte'
	import EmptyState from '../atoms/EmptyState.svelte'
	import type { ProjectSummary } from '#lib/types/api.js'

	let {
		projects
	}: {
		projects: ProjectSummary[]
	} = $props()
</script>

{#if projects.length === 0}
	<EmptyState
		title="No projects yet"
		description="Create a project to group your web services."
	>
		{#snippet icon()}
			<FolderKanban class="size-5" />
		{/snippet}
		{#snippet actions()}
			<Button href="/apps/new">
				<Plus class="size-4" />
				<span>New app</span>
			</Button>
		{/snippet}
	</EmptyState>
{:else}
	<div
		class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
	>
		<Table.Root>
			<Table.Header>
				<Table.Row class="border-border hover:bg-transparent">
					<Table.Head
						class="h-9 px-4 text-xs font-medium text-muted-foreground"
					>
						Project
					</Table.Head>
					<Table.Head
						class="hidden h-9 px-4 text-xs font-medium text-muted-foreground sm:table-cell"
					>
						Services
					</Table.Head>
					<Table.Head
						class="h-9 px-4 text-right text-xs font-medium text-muted-foreground"
					>
						Status
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each projects as project (project.id)}
					<Table.Row class="border-border transition hover:bg-hover">
						<Table.Cell class="px-4 py-3">
							<div class="flex items-start gap-3">
								<span
									class="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-muted-foreground"
								>
									<FolderKanban class="size-4" />
								</span>
								<div class="min-w-0">
									<div class="flex items-center gap-2">
										<a
											href={`/projects/${project.id}`}
											class="font-medium text-foreground hover:text-accent-text hover:underline"
										>
											{project.name}
										</a>
										{#if project.is_default}
											<span
												class="rounded-full border border-border bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground"
											>
												Default
											</span>
										{/if}
									</div>
									{#if project.description}
										<div class="mt-0.5 truncate text-xs text-muted-foreground">
											{project.description}
										</div>
									{/if}
									<div class="mt-0.5 text-xs text-muted-foreground sm:hidden">
										{project.app_count}
										{project.app_count === 1 ? 'service' : 'services'}
									</div>
								</div>
							</div>
						</Table.Cell>
						<Table.Cell
							class="hidden px-4 py-3 text-[13px] text-fg2 sm:table-cell"
						>
							{project.app_count}
							{project.app_count === 1 ? 'service' : 'services'}
						</Table.Cell>
						<Table.Cell class="px-4 py-3 text-right">
							<div class="inline-flex items-center gap-3">
								{#if project.app_count > 0}
									<StatusBadge
										label={`${project.running_count}/${project.app_count} running`}
										tone={project.running_count === project.app_count
											? 'ok'
											: 'warn'}
									/>
								{:else}
									<StatusBadge label="Empty" tone="muted" />
								{/if}
								<a
									href={`/projects/${project.id}`}
									aria-label={`Open project ${project.name}`}
									class="inline-flex items-center text-muted-foreground hover:text-foreground"
								>
									<ArrowRight class="size-4" />
								</a>
							</div>
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
