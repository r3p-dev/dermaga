<script lang="ts">
	import { FolderKanban, Plus } from '@lucide/svelte'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import ServiceIcon from '../atoms/ServiceIcon.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'
	import EmptyState from '../atoms/EmptyState.svelte'
	import type { AppSummary } from '#lib/types/api.js'

	let {
		apps
	}: {
		apps: AppSummary[]
	} = $props()

	function appStatus(
		app: AppSummary
	): 'running' | 'deploying' | 'failed' | 'stopped' {
		const st = (
			app.runtime?.state ||
			app.last_deployment?.status ||
			''
		).toLowerCase()
		if (st === 'running' || st === 'live' || st === 'succeeded')
			return 'running'
		if (st === 'failed' || st === 'error' || st === 'crash_loop')
			return 'failed'
		if (st === 'stopped' || st === 'inactive' || st === 'cancelled')
			return 'stopped'
		return 'deploying'
	}

	function statusLabel(
		s: 'running' | 'deploying' | 'failed' | 'stopped'
	): string {
		if (s === 'deploying') return 'Deploying'
		if (s === 'failed') return 'Failed'
		if (s === 'stopped') return 'Stopped'
		return 'Running'
	}
</script>

{#if apps.length === 0}
	<EmptyState
		title="No apps yet"
		description="Connect a GitHub repository and deploy your first web service with zero downtime."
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
						App
					</Table.Head>
					<Table.Head
						class="hidden h-9 px-4 text-xs font-medium text-muted-foreground sm:table-cell"
					>
						Domain
					</Table.Head>
					<Table.Head
						class="hidden h-9 px-4 text-xs font-medium text-muted-foreground md:table-cell"
					>
						Last deploy
					</Table.Head>
					<Table.Head
						class="h-9 px-4 text-right text-xs font-medium text-muted-foreground"
					>
						Status
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each apps as app (app.id)}
					{@const st = appStatus(app)}
					<Table.Row class="border-border transition hover:bg-hover">
						<Table.Cell class="px-4 py-3">
							<div class="flex items-start gap-3">
								<ServiceIcon kind="git" size="sm" class="mt-0.5" />
								<div class="min-w-0">
									<a
										href={`/apps/${app.id}`}
										class="font-medium text-foreground hover:text-accent-text hover:underline"
									>
										{app.name}
									</a>
									<div class="truncate font-mono text-xs text-muted-foreground">
										{app.repo_full_name} ({app.branch})
									</div>
								</div>
							</div>
						</Table.Cell>

						<Table.Cell class="hidden px-4 py-3 sm:table-cell">
							{#if app.primary_domain}
								<a
									href={`https://${app.primary_domain}`}
									target="_blank"
									rel="noopener noreferrer"
									class="font-mono text-xs text-accent-text hover:underline"
								>
									{app.primary_domain}
								</a>
							{:else}
								<span class="text-xs text-muted-foreground">—</span>
							{/if}
						</Table.Cell>

						<Table.Cell class="hidden px-4 py-3 md:table-cell">
							{#if app.last_deployment}
								<div class="text-[13px] text-foreground">
									r{app.last_deployment.release_number}
								</div>
								{#if app.last_deployment.commit_hash}
									<div class="font-mono text-[11.5px] text-muted-foreground">
										{app.last_deployment.commit_hash.slice(0, 7)}
									</div>
								{/if}
							{:else}
								<span class="text-xs text-muted-foreground">
									Never deployed
								</span>
							{/if}
						</Table.Cell>

						<Table.Cell class="px-4 py-3 text-right">
							<StatusBadge label={statusLabel(st)} pulse={st === 'deploying'} />
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
