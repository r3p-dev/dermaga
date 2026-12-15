<script lang="ts">
	import * as Table from '#lib/components/ui/table/index.js'
	import StatusBadge from '../atoms/StatusBadge.svelte'
	import SlotBadge from '../atoms/SlotBadge.svelte'
	export interface DeploymentRow {
		id: string
		appId: string
		serviceName: string
		commit: string
		branch: string
		status: 'running' | 'deploying' | 'failed' | 'stopped'
		slot: 'blue' | 'green'
		duration: string
		relativeTime: string
	}

	let {
		deployments,
		showProject = true
	}: {
		deployments: DeploymentRow[]
		showProject?: boolean
	} = $props()

	function statusLabel(s: DeploymentRow['status']): string {
		if (s === 'deploying') return 'Deploying'
		if (s === 'failed') return 'Failed'
		if (s === 'stopped') return 'Stopped'
		return 'Running'
	}
</script>

<div
	class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
>
	<Table.Root>
		<Table.Header>
			<Table.Row class="border-border hover:bg-transparent">
				<Table.Head class="h-9 px-4 text-xs font-medium text-muted-foreground">
					Deployment
				</Table.Head>
				{#if showProject}
					<Table.Head
						class="h-9 px-4 text-xs font-medium text-muted-foreground"
					>
						Service
					</Table.Head>
				{/if}
				<Table.Head
					class="hidden h-9 px-4 text-xs font-medium text-muted-foreground sm:table-cell"
				>
					Commit
				</Table.Head>
				<Table.Head
					class="hidden h-9 px-4 text-xs font-medium text-muted-foreground md:table-cell"
				>
					Slot
				</Table.Head>
				<Table.Head
					class="hidden h-9 px-4 text-xs font-medium text-muted-foreground lg:table-cell"
				>
					Duration
				</Table.Head>
				<Table.Head
					class="h-9 px-4 text-right text-xs font-medium text-muted-foreground"
				>
					Status
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each deployments as dep (dep.id)}
				<Table.Row class="border-border transition hover:bg-hover">
					<Table.Cell class="px-4 py-2.5">
						<a
							href={`/deployments/${dep.id}`}
							class="font-mono text-[12.5px] font-medium text-accent-text hover:underline"
						>
							#{dep.id}
						</a>
						<span class="ml-2 text-xs text-muted-foreground">
							{dep.relativeTime}
						</span>
					</Table.Cell>

					{#if showProject}
						<Table.Cell class="px-4 py-2.5">
							<a
								href={`/apps/${dep.appId}`}
								class="text-[13px] font-medium text-foreground hover:underline"
							>
								{dep.serviceName}
							</a>
						</Table.Cell>
					{/if}

					<Table.Cell class="hidden px-4 py-2.5 sm:table-cell">
						<span class="font-mono text-xs text-foreground">{dep.commit}</span>
						<span class="ml-1.5 text-xs text-muted-foreground">
							{dep.branch}
						</span>
					</Table.Cell>

					<Table.Cell class="hidden px-4 py-2.5 md:table-cell">
						<SlotBadge name={dep.slot} />
					</Table.Cell>

					<Table.Cell
						class="hidden px-4 py-2.5 font-mono text-xs text-muted-foreground lg:table-cell"
					>
						{dep.duration}
					</Table.Cell>

					<Table.Cell class="px-4 py-2.5 text-right">
						<StatusBadge
							label={statusLabel(dep.status)}
							pulse={dep.status === 'deploying'}
						/>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
