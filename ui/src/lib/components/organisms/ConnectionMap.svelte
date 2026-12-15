<script lang="ts">
	import { ArrowRight, Globe, Shield } from '@lucide/svelte'
	import ServiceIcon from '../atoms/ServiceIcon.svelte'
	import type { ProjectServiceRef } from '#lib/mocks/projects.js'

	let {
		services
	}: {
		services: ProjectServiceRef[]
	} = $props()

	let publicApps = $derived(services.filter((s) => s.kind !== 'database' && s.domain))
	let internalApps = $derived(services.filter((s) => s.kind !== 'database' && !s.domain))
	let databases = $derived(services.filter((s) => s.kind === 'database'))
</script>

<section class="space-y-2.5">
	<div class="flex items-center justify-between">
		<h2 class="text-sm font-semibold tracking-tight text-foreground">
			How it connects
		</h2>
		<span class="text-xs text-muted-foreground">Private project network</span>
	</div>

	<div
		class="flex flex-col gap-4 rounded-xl border border-border bg-card p-4 shadow-(--shadow-panel) md:flex-row md:items-center md:justify-between"
	>
		<!-- Internet / Traefik -->
		<div class="flex items-center gap-2.5 rounded-lg border border-border bg-muted/50 px-3 py-2">
			<Globe class="size-4 text-accent-text" />
			<div class="text-xs">
				<div class="font-medium text-foreground">HTTPS · Traefik</div>
				<div class="text-muted-foreground">Auto TLS edge</div>
			</div>
		</div>

		<ArrowRight class="hidden size-4 shrink-0 text-muted-foreground md:block" />

		<!-- Apps -->
		<div class="flex flex-1 flex-wrap items-center gap-2">
			{#each [...publicApps, ...internalApps] as app (app.id)}
				<a
					href={`/apps/${app.id}`}
					class="flex items-center gap-2 rounded-lg border border-border bg-background px-2.5 py-1.5 text-xs transition hover:border-line2 hover:bg-hover"
				>
					<ServiceIcon kind={app.kind} size="sm" />
					<div>
						<div class="font-medium text-foreground">{app.name}</div>
						<div class="font-mono text-[11px] text-muted-foreground">
							{app.domain ?? 'internal'}
						</div>
					</div>
				</a>
			{:else}
				<span class="text-xs text-muted-foreground">No app services</span>
			{/each}
		</div>

		{#if databases.length > 0}
			<ArrowRight class="hidden size-4 shrink-0 text-muted-foreground md:block" />
			<div class="flex flex-wrap items-center gap-2">
				{#each databases as db (db.id)}
					<a
						href={`/databases/${db.id}`}
						class="flex items-center gap-2 rounded-lg border border-border bg-background px-2.5 py-1.5 text-xs transition hover:border-line2 hover:bg-hover"
					>
						<ServiceIcon kind="database" size="sm" />
						<div>
							<div class="flex items-center gap-1 font-medium text-foreground">
								<span>{db.name}</span>
								<Shield class="size-3 text-ok" />
							</div>
							<div class="font-mono text-[11px] text-muted-foreground">
								{db.name}:5432
							</div>
						</div>
					</a>
				{/each}
			</div>
		{/if}
	</div>
</section>
