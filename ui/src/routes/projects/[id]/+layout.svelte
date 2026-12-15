<script lang="ts">
	import { page } from '$app/state'
	import { Plus } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import ProjectDot from '#lib/components/atoms/ProjectDot.svelte'
	import StatusBadge from '#lib/components/atoms/StatusBadge.svelte'
	import TabNav, { type TabItem } from '#lib/components/molecules/TabNav.svelte'
	import { MOCK_PROJECTS } from '#lib/mocks/projects.js'

	let { children } = $props()

	let projectId = $derived(page.params.id ?? 'default')
	let pathname = $derived(page.url.pathname)

	let project = $derived(
		MOCK_PROJECTS.find((p) => p.id === projectId) ?? {
			id: projectId,
			name: projectId,
			description: 'Project workspace',
			color: '#5b58a8',
			environment: 'production',
			services: [],
			domains: [],
			lastDeployRelative: '—',
			status: 'stopped' as const
		}
	)

	let tabs = $derived<TabItem[]>([
		{ label: 'Services', href: `/projects/${projectId}` },
		{ label: 'Variables', href: `/projects/${projectId}/variables` },
		{ label: 'Activity', href: `/projects/${projectId}/activity` },
		{ label: 'Settings', href: `/projects/${projectId}/settings` }
	])

	let activeTab = $derived.by(() => {
		if (pathname.endsWith('/variables')) return `/projects/${projectId}/variables`
		if (pathname.endsWith('/activity')) return `/projects/${projectId}/activity`
		if (pathname.endsWith('/settings')) return `/projects/${projectId}/settings`
		return `/projects/${projectId}`
	})

	let isNewService = $derived(pathname.endsWith('/services/new'))
</script>

<svelte:head>
	<title>{project.name} &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	{#if !isNewService}
		<div class="space-y-4">
			<div class="flex flex-wrap items-center justify-between gap-4">
				<div class="flex items-center gap-3">
					<ProjectDot color={project.color} class="size-3 rounded-[4px]" />
					<div>
						<div class="flex items-center gap-2.5">
							<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
								{project.name}
							</h1>
							<StatusBadge label={project.environment} tone="muted" dot={false} />
						</div>
						{#if project.description}
							<p class="mt-0.5 text-[13px] text-muted-foreground">
								{project.description}
							</p>
						{/if}
					</div>
				</div>

				<Button
					href={`/projects/${projectId}/services/new`}
					class="h-[34px] gap-1.5 text-[13px]"
				>
					<Plus class="size-4" />
					<span>Add service</span>
				</Button>
			</div>

			<TabNav items={tabs} activeValue={activeTab} ariaLabel="Project sections" />
		</div>
	{/if}

	{@render children()}
</div>
