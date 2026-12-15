<script lang="ts">
	import { page } from '$app/state'
	import { listApps } from '#lib/api.js'
	import type { AppSummary } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { ArrowRight } from '@lucide/svelte'
	import ServiceGroupList from '#lib/components/organisms/ServiceGroupList.svelte'
	import ConnectionMap from '#lib/components/organisms/ConnectionMap.svelte'
	import { MOCK_PROJECTS, type ProjectServiceRef } from '#lib/mocks/projects.js'

	let projectId = $derived(page.params.id ?? 'default')
	let realApps = $state<AppSummary[]>([])

	onMount(async () => {
		try {
			const res = await listApps()
			realApps = res.apps || []
		} catch {
			// Ignore if not loaded or offline
		}
	})

	let services = $derived.by<ProjectServiceRef[]>(() => {
		if (projectId === 'default' || projectId === 'apps') {
			return realApps.map((a) => {
				const st =
					a.runtime?.state?.toLowerCase() ??
					a.last_deployment?.status?.toLowerCase() ??
					'running'
				return {
					id: a.id,
					name: a.name,
					kind: 'git' as const,
					status:
						st === 'running' || st === 'live'
							? ('running' as const)
							: st === 'failed' || st === 'error'
								? ('failed' as const)
								: st === 'stopped' || st === 'inactive'
									? ('stopped' as const)
									: ('deploying' as const),
					domain: a.primary_domain || undefined
				}
			})
		}
		return MOCK_PROJECTS.find((p) => p.id === projectId)?.services ?? []
	})
</script>

<div class="space-y-8">
	<ServiceGroupList
		{projectId}
		{services}
		newServiceHref={`/projects/${projectId}/services/new`}
	/>

	{#if services.length > 0}
		<ConnectionMap {services} />

		<section class="space-y-2.5">
			<div class="flex items-center justify-between">
				<h2 class="text-sm font-semibold tracking-tight text-foreground">
					Shared variables
				</h2>
				<a
					href={`/projects/${projectId}/variables`}
					class="inline-flex items-center gap-1 text-xs font-medium text-accent-text hover:underline"
				>
					<span>Manage</span>
					<ArrowRight class="size-3.5" />
				</a>
			</div>
			<div class="rounded-xl border border-border bg-card px-4 py-3 text-[13px] text-fg2 shadow-(--shadow-panel)">
				Shared variables are injected into all services in <span class="font-medium text-foreground">{projectId}</span> at build and runtime.
			</div>
		</section>
	{/if}
</div>
