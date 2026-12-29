<script lang="ts">
	import { untrack } from 'svelte'
	import { listVersions } from '#lib/api.js'
	import { appWorkspace, asSummary } from '#lib/app.js'
	import { appHealth } from '#lib/home.js'
	import { fullDate } from '#lib/time.js'
	import {
		sentBy,
		versionBadge,
		versionCode,
		versionName
	} from '#lib/versions.js'
	import type {
		AppDeploymentsResponse,
		DeploymentInfo
	} from '#lib/types/api.js'
	import * as Table from '#lib/components/ui/table/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import Failure from '#lib/components/molecules/Failure.svelte'
	import FilterMenu from '#lib/components/molecules/FilterMenu.svelte'
	import MoreOptions from '#lib/components/molecules/MoreOptions.svelte'
	import SectionHead from '#lib/components/molecules/SectionHead.svelte'
	import TablePagination from '#lib/components/molecules/TablePagination.svelte'
	import BuildAgain from '#lib/components/organisms/BuildAgain.svelte'
	import GoBackDialog from '#lib/components/organisms/GoBackDialog.svelte'

	const workspace = appWorkspace()
	let app = $derived(workspace.app)

	const LIMIT = 6
	let result = $state<'' | 'online' | 'failed' | 'skipped'>('')
	let offset = $state(0)
	let list = $state<AppDeploymentsResponse | null>(null)
	let error = $state<string | null>(null)
	let backOpen = $state(false)
	let chosen = $state<DeploymentInfo | null>(null)

	async function load() {
		const [r, o] = [result, offset]
		try {
			const next = await listVersions(app.id, LIMIT, o, r)
			if (r !== result || o !== offset) return
			list = next
			error = null
		} catch (err) {
			error = err instanceof Error ? err.message : 'The list did not load.'
		}
	}

	// A new version, or a new status of one, changes the list.
	let news = $derived(app.deployments.map((d) => d.id + d.status).join())
	$effect(() => {
		void [news, result, offset]
		untrack(load)
	})

	let stopped = $derived(appHealth(asSummary(app)) !== 'up')
</script>

<SectionHead
	title="All versions"
	text="Every change you put online is kept here. The last 5 can come back in a few seconds."
>
	<FilterMenu
		label="Show"
		align="end"
		bind:value={
			() => result,
			(v) => {
				result = v
				offset = 0
			}
		}
		items={[
			['', 'All'],
			['online', 'Online'],
			['failed', 'Failed'],
			['skipped', 'Skipped']
		]}
	/>
</SectionHead>

{#if error}
	<Failure text={error} onRetry={load} />
{:else if !list}
	<div role="status">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-96 rounded-xl" />
	</div>
{:else if list.total === 0}
	<EmptyState
		title={result ? 'No version matches' : 'No versions yet'}
		description={result
			? 'Choose another result above.'
			: 'The first one appears when you put the app online.'}
	/>
{:else}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Change</Table.Head>
				<Table.Head class="max-sm:hidden">Started</Table.Head>
				<Table.Head class="max-sm:hidden">
					<span class="sr-only">Result</span>
				</Table.Head>
				<Table.Head class="pr-0">
					<span class="sr-only">Actions</span>
				</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each list.deployments as d (d.id)}
				{@const badge = versionBadge(d.status, stopped)}
				{@const name = versionName(d)}
				<Table.Row>
					<Table.Cell>
						<b class="font-semibold wrap-anywhere">
							{#if badge}{name}{:else}<a
									class="touch-area hover:underline"
									href={`/deployments/${d.id}`}
								>
									{name}
								</a>{/if}
						</b>
						<div>
							<span class="text-sm wrap-anywhere text-muted-foreground">
								{[versionCode(d), sentBy(d)].filter(Boolean).join(', ')}
							</span>
						</div>
						<div class="mt-1 text-sm text-muted-foreground sm:hidden">
							{fullDate(new Date(d.started_at))}
							{#if badge}<StatusBadge {...badge} class="mt-1.5" />{/if}
						</div>
					</Table.Cell>
					<Table.Cell class="whitespace-nowrap max-sm:hidden">
						{fullDate(new Date(d.started_at))}
					</Table.Cell>
					<Table.Cell class="max-sm:hidden">
						{#if badge}<StatusBadge {...badge} />{/if}
					</Table.Cell>
					<Table.Cell class="pr-0">
						<div class="flex justify-end">
							{#if d.rollback_eligible && d.id !== app.active_release_id}
								<Button
									variant="secondary"
									size="sm"
									aria-label={`Go back to this: ${name}`}
									onclick={() => {
										chosen = d
										backOpen = true
									}}
								>
									<span>
										Go back <span class="max-sm:hidden">to this</span>
									</span>
								</Button>
							{:else}
								<a
									href={`/deployments/${d.id}`}
									aria-label={`Open log: ${name}`}
									class="touch-area font-semibold whitespace-nowrap text-accent-text hover:underline max-sm:py-2.5"
								>
									Open log
								</a>
							{/if}
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	<TablePagination
		total={list.total}
		limit={LIMIT}
		{offset}
		noun={['version', 'versions']}
		onPageChange={(o) => (offset = o)}
	/>
{/if}

<MoreOptions>
	<BuildAgain {app} />
</MoreOptions>

<GoBackDialog bind:open={backOpen} {app} version={chosen} />
