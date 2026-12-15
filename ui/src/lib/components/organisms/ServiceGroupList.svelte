<script lang="ts">
	import { ArrowUpRight, Box, Plus } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import ServiceIcon from '../atoms/ServiceIcon.svelte'
	import StatusBadge from '../atoms/StatusBadge.svelte'
	import EmptyState from '../atoms/EmptyState.svelte'
	import type { ProjectServiceRef } from '#lib/mocks/projects.js'

	let {
		projectId,
		services,
		newServiceHref
	}: {
		projectId: string
		services: ProjectServiceRef[]
		newServiceHref: string
	} = $props()

	let apps = $derived(services.filter((s) => s.kind !== 'database'))
	let databases = $derived(services.filter((s) => s.kind === 'database'))

	function serviceHref(svc: ProjectServiceRef): string {
		if (svc.kind === 'database') return `/databases/${svc.id}`
		return `/apps/${svc.id}`
	}

	function statusLabel(s: ProjectServiceRef['status']): string {
		if (s === 'deploying') return 'Deploying'
		if (s === 'failed') return 'Failed'
		if (s === 'stopped') return 'Stopped'
		return 'Running'
	}
</script>

{#if services.length === 0}
	<EmptyState
		title="No services in this project yet"
		description="Add an application from GitHub, a Docker image, or a managed database to get started."
	>
		{#snippet icon()}
			<Box class="size-5" />
		{/snippet}
		{#snippet actions()}
			<Button href={newServiceHref}>
				<Plus class="size-4" />
				<span>Add the first service</span>
			</Button>
		{/snippet}
	</EmptyState>
{:else}
	<div class="space-y-6">
		<!-- Applications -->
		<section class="space-y-2.5">
			<div class="flex items-center justify-between">
				<h2 class="text-sm font-semibold tracking-tight text-foreground">
					Applications
				</h2>
				<span class="text-xs text-muted-foreground">{apps.length}</span>
			</div>

			{#if apps.length === 0}
				<div
					class="rounded-xl border border-dashed border-line2 bg-card/50 px-4 py-6 text-center text-[13px] text-muted-foreground"
				>
					No applications in {projectId} yet.
					<a href={newServiceHref} class="ml-1 font-medium text-accent-text hover:underline">
						Add an app
					</a>
				</div>
			{:else}
				<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
					{#each apps as svc (svc.id)}
						<a
							href={serviceHref(svc)}
							class="flex items-center justify-between gap-4 border-b border-border px-4 py-3 transition hover:bg-hover last:border-b-0"
						>
							<div class="flex min-w-0 items-center gap-3">
								<ServiceIcon kind={svc.kind} />
								<div class="min-w-0">
									<div class="flex items-center gap-2">
										<span class="font-medium text-foreground">{svc.name}</span>
										<span class="rounded bg-muted px-1.5 py-px font-mono text-[11px] text-muted-foreground">
											{svc.kind === 'docker' ? 'Docker' : 'GitHub'}
										</span>
									</div>
									<div class="mt-0.5 truncate text-xs text-muted-foreground">
										{#if svc.domain}
											<span class="inline-flex items-center gap-1 font-mono text-accent-text">
												{svc.domain}
												<ArrowUpRight class="size-3" />
											</span>
										{:else}
											<span>Internal worker · no public domain</span>
										{/if}
									</div>
								</div>
							</div>
							<StatusBadge
								label={statusLabel(svc.status)}
								pulse={svc.status === 'deploying'}
							/>
						</a>
					{/each}
				</div>
			{/if}
		</section>

		<!-- Databases -->
		<section class="space-y-2.5">
			<div class="flex items-center justify-between">
				<h2 class="text-sm font-semibold tracking-tight text-foreground">
					Databases
				</h2>
				<span class="text-xs text-muted-foreground">{databases.length}</span>
			</div>

			{#if databases.length === 0}
				<div
					class="rounded-xl border border-dashed border-line2 bg-card/50 px-4 py-6 text-center text-[13px] text-muted-foreground"
				>
					No databases attached.
					<a href={`${newServiceHref}?kind=database`} class="ml-1 font-medium text-accent-text hover:underline">
						Add a database
					</a>
				</div>
			{:else}
				<div class="overflow-hidden rounded-xl border border-border bg-card shadow-(--shadow-panel)">
					{#each databases as db (db.id)}
						<a
							href={serviceHref(db)}
							class="flex items-center justify-between gap-4 border-b border-border px-4 py-3 transition hover:bg-hover last:border-b-0"
						>
							<div class="flex min-w-0 items-center gap-3">
								<ServiceIcon kind="database" />
								<div class="min-w-0">
									<div class="font-medium text-foreground">{db.name}</div>
									<div class="mt-0.5 font-mono text-xs text-muted-foreground">
										{db.name}:5432 · private network
									</div>
								</div>
							</div>
							<StatusBadge
								label={statusLabel(db.status)}
								pulse={db.status === 'deploying'}
							/>
						</a>
					{/each}
				</div>
			{/if}
		</section>
	</div>
{/if}
