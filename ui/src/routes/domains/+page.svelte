<script lang="ts">
	import { getDomains, listApps } from '#lib/api.js'
	import type { DomainView } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { Globe } from '@lucide/svelte'
	import * as Table from '#lib/components/ui/table/index.js'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import EmptyState from '#lib/components/atoms/EmptyState.svelte'

	interface GlobalDomainRow {
		appId: string
		appName: string
		view: DomainView
	}

	let rows = $state<GlobalDomainRow[]>([])
	let loading = $state(true)

	onMount(async () => {
		try {
			const res = await listApps()
			const apps = res.apps || []
			const all = await Promise.all(
				apps.map(async (app) => {
					try {
						const dRes = await getDomains(app.id)
						return (dRes.domains || []).map((view) => ({
							appId: app.id,
							appName: app.name,
							view
						}))
					} catch {
						return []
					}
				})
			)
			rows = all.flat()
		} catch {
			rows = []
		} finally {
			loading = false
		}
	})
</script>

<svelte:head>
	<title>Domains &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div>
		<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
			Domains
		</h1>
		<p class="mt-0.5 text-[13px] text-muted-foreground">
			All configured hostnames, DNS verification, and Let's Encrypt certificate
			state.
		</p>
	</div>

	{#if loading}
		<div
			class="rounded-xl border border-border bg-card p-8 text-center text-[13px] text-muted-foreground"
		>
			Loading domains…
		</div>
	{:else if rows.length === 0}
		<EmptyState
			title="No domains configured"
			description="Add a domain inside any application's Domains tab to route HTTPS traffic."
		>
			{#snippet icon()}
				<Globe class="size-5" />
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
							Domain
						</Table.Head>
						<Table.Head
							class="h-9 px-4 text-xs font-medium text-muted-foreground"
						>
							Service
						</Table.Head>
						<Table.Head
							class="h-9 px-4 text-xs font-medium text-muted-foreground"
						>
							Role
						</Table.Head>
						<Table.Head
							class="h-9 px-4 text-xs font-medium text-muted-foreground"
						>
							DNS
						</Table.Head>
						<Table.Head
							class="h-9 px-4 text-right text-xs font-medium text-muted-foreground"
						>
							Certificate
						</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each rows as row (row.appId + row.view.domain)}
						<Table.Row class="border-border transition hover:bg-hover">
							<Table.Cell class="px-4 py-3 font-mono text-[13px]">
								<a
									href={`https://${row.view.domain}`}
									target="_blank"
									rel="noopener noreferrer"
									class="text-accent-text hover:underline"
								>
									{row.view.domain}
								</a>
							</Table.Cell>
							<Table.Cell class="px-4 py-3">
								<a
									href={`/apps/${row.appId}/domains`}
									class="font-medium text-foreground hover:underline"
								>
									{row.appName}
								</a>
							</Table.Cell>
							<Table.Cell
								class="px-4 py-3 text-xs text-muted-foreground capitalize"
							>
								{row.view.role}
							</Table.Cell>
							<Table.Cell class="px-4 py-3">
								<StatusBadge
									label={row.view.dns_verified ? 'Verified' : 'Pending'}
									tone={row.view.dns_verified ? 'ok' : 'warn'}
								/>
							</Table.Cell>
							<Table.Cell class="px-4 py-3 text-right">
								<StatusBadge
									label={row.view.certificate?.status || 'pending'}
									tone={row.view.certificate?.status === 'active'
										? 'ok'
										: 'warn'}
									dot={false}
								/>
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
		</div>
	{/if}
</div>
