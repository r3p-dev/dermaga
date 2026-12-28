<script lang="ts">
	import { getContext } from 'svelte'
	import type { AppDetailResponse } from '#lib/types/api.js'
	import { RotateCcw } from '@lucide/svelte'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { getDeploymentStatus } from '#lib/status.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import RollbackDialog from '#lib/components/organisms/RollbackDialog.svelte'

	const ctx = getContext<{
		readonly app: AppDetailResponse | null
	}>('appWorkspace')

	let app = $derived(ctx.app)
	let deployments = $derived(app?.deployments ?? [])

	let rollbackOpen = $state(false)
	let targetDepId = $state('')
	let targetRelease = $state<number | undefined>(undefined)

	function openRollback(depId: string, releaseNumber: number) {
		targetDepId = depId
		targetRelease = releaseNumber
		rollbackOpen = true
	}
</script>

{#if app}
	<div
		class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)"
	>
		<Table.Root>
			<Table.Header>
				<Table.Row class="border-border hover:bg-transparent">
					<Table.Head
						class="h-9 px-4 text-xs font-medium text-muted-foreground"
					>
						Release
					</Table.Head>
					<Table.Head
						class="h-9 px-4 text-xs font-medium text-muted-foreground"
					>
						Commit
					</Table.Head>
					<Table.Head
						class="hidden h-9 px-4 text-xs font-medium text-muted-foreground md:table-cell"
					>
						Release
					</Table.Head>
					<Table.Head
						class="hidden h-9 px-4 text-xs font-medium text-muted-foreground sm:table-cell"
					>
						Started
					</Table.Head>
					<Table.Head
						class="h-9 px-4 text-xs font-medium text-muted-foreground"
					>
						Status
					</Table.Head>
					<Table.Head
						class="h-9 px-4 text-right text-xs font-medium text-muted-foreground"
					>
						Actions
					</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each deployments as dep (dep.id)}
					<Table.Row class="border-border transition hover:bg-hover">
						<Table.Cell class="px-4 py-2.5">
							<a
								href={`/deployments/${dep.id}`}
								class="font-mono text-[13px] font-medium text-accent-text hover:underline"
							>
								#{dep.release_number}
							</a>
							{#if dep.trigger}
								<span class="ml-1.5 text-[11px] text-muted-foreground">
									{dep.trigger}
								</span>
							{/if}
						</Table.Cell>
						<Table.Cell class="px-4 py-2.5">
							<div class="font-mono text-xs text-foreground">
								{dep.commit_hash?.slice(0, 7) || 'HEAD'}
							</div>
							{#if dep.commit_message}
								<div
									class="max-w-[260px] truncate text-xs text-muted-foreground"
								>
									{dep.commit_message}
								</div>
							{/if}
							{#if dep.error_message}
								<div class="mt-0.5 text-xs text-err">
									{dep.error_message}
								</div>
							{/if}
						</Table.Cell>
						<Table.Cell
							class="hidden px-4 py-2.5 font-mono text-xs text-muted-foreground md:table-cell"
						>
							r{dep.release_number}
						</Table.Cell>
						<Table.Cell
							class="hidden px-4 py-2.5 text-xs text-muted-foreground sm:table-cell"
						>
							{new Date(dep.started_at).toLocaleString()}
						</Table.Cell>
						<Table.Cell class="px-4 py-2.5">
							{@const depMeta = getDeploymentStatus(dep.status)}
							<StatusBadge
								label={depMeta.label}
								tone={depMeta.tone}
								pulse={depMeta.pulse}
							/>
						</Table.Cell>
						<Table.Cell class="px-4 py-2.5 text-right">
							{#if dep.rollback_eligible}
								<Button
									variant="outline"
									size="sm"
									onclick={() => openRollback(dep.id, dep.release_number)}
									class="h-7 gap-1.5 px-2.5 text-xs"
								>
									<RotateCcw class="size-3" />
									<span>Roll back</span>
								</Button>
							{/if}
						</Table.Cell>
					</Table.Row>
				{:else}
					<Table.Row>
						<Table.Cell
							colspan={6}
							class="px-4 py-8 text-center text-[13px] text-muted-foreground"
						>
							No deployments yet.
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>

	<RollbackDialog
		bind:open={rollbackOpen}
		appId={app.id}
		deploymentId={targetDepId}
		releaseNumber={targetRelease}
		autoDeploy={app.auto_deploy}
		branch={app.branch}
		volumeCount={app.volume_count}
	/>
{/if}
