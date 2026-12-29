<script lang="ts">
	import { untrack } from 'svelte'
	import { page } from '$app/state'
	import { Database, Box, Plus } from '@lucide/svelte'
	import { getProject } from '#lib/api.js'
	import { isUpdating } from '#lib/home.js'
	import { setProjectWorkspace } from '#lib/project.js'
	import type { ProjectDetailResponse } from '#lib/types/api.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
	import { Skeleton } from '#lib/components/ui/skeleton/index.js'
	import LetterTile from '#lib/components/atoms/LetterTile.svelte'
	import TabNav from '#lib/components/molecules/TabNav.svelte'
	import CreateDatabaseDialog from '#lib/components/organisms/CreateDatabaseDialog.svelte'
	import UpdateAllApps from '#lib/components/organisms/UpdateAllApps.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	let { children } = $props()

	let projectId = $derived(page.params.id ?? '')
	let base = $derived(`/projects/${projectId}`)

	let detail = $state<ProjectDetailResponse | null>(null)
	let error = $state<string | null>(null)
	let databaseOpen = $state(false)

	async function refresh() {
		const id = projectId
		try {
			const next = await getProject(id)
			if (id !== projectId) return
			detail = next
			error = null
		} catch (err) {
			if (id !== projectId) return
			error = err instanceof Error ? err.message : 'The project did not load.'
		}
	}

	setProjectWorkspace({
		get detail() {
			return detail!
		},
		refresh
	})

	$effect(() => {
		const id = projectId
		// Reading `detail` here must not make every load start the next one.
		if (untrack(() => detail?.project.id) !== id) detail = null
		refresh()
	})

	// While something is updating, the list follows it.
	let busy = $derived(detail?.apps.some(isUpdating) ?? false)
	$effect(() => {
		if (!busy) return
		const timer = setInterval(refresh, 5_000)
		return () => clearInterval(timer)
	})

	let isEmpty = $derived(
		detail !== null && detail.apps.length + detail.databases.length === 0
	)
	let newAppHref = $derived(
		`/apps/new?project=${encodeURIComponent(projectId)}`
	)
</script>

<svelte:head>
	<title>{detail?.project.name ?? 'Project'} &bull; dermaga</title>
</svelte:head>

{#snippet addPart(big: boolean)}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<Button {...props} size={big ? 'lg' : 'default'}>
					<Plus />
					Add app or database
				</Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align={big ? 'center' : 'end'}>
			<DropdownMenu.Item>
				{#snippet child({ props })}
					<a {...props} href={newAppHref}><Box />App</a>
				{/snippet}
			</DropdownMenu.Item>
			<DropdownMenu.Item onclick={() => (databaseOpen = true)}>
				<Database />Database
			</DropdownMenu.Item>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#if detail}
	{@const project = detail.project}
	<PageHeader
		title={project.name}
		subtitle={project.description ||
			(project.is_default ? 'Apps without a project' : undefined)}
	>
		{#snippet leading()}
			<LetterTile
				name={project.name}
				isDefault={project.is_default}
				class="size-12 rounded-lg text-[20px] sm:size-15 sm:rounded-[17px] sm:text-[25px]"
			/>
		{/snippet}
		{#snippet actions()}
			{#if page.url.pathname === `${base}/variables`}
				{#if detail && detail.apps.length > 0}
					<UpdateAllApps projectName={project.name} apps={detail.apps} />
				{/if}
			{:else if page.url.pathname === base && !isEmpty}
				{@render addPart(false)}
			{/if}
		{/snippet}
	</PageHeader>

	<TabNav
		class="mt-3 sm:mt-6"
		ariaLabel="Project"
		activeValue={page.url.pathname}
		items={[
			{ label: 'Parts', href: base },
			{ label: 'Shared variables', href: `${base}/variables` },
			{ label: 'Settings', href: `${base}/settings` }
		]}
	/>

	{#if error}
		<p role="alert" class="mt-5 rounded-xl bg-warn-bg px-6 py-4 text-warn">
			This page may be old: {error}
		</p>
	{/if}

	{#if isEmpty && page.url.pathname === base}
		<div class="mt-14 text-center">
			<h2 class="text-2xl font-bold tracking-[-0.02em]">
				This project is empty
			</h2>
			<p class="mt-1.5 mb-6 text-lg text-fg2">
				Add the first part. Parts in one project can talk to each other.
			</p>
			{@render addPart(true)}
		</div>
	{:else}
		{#key project.id}
			{@render children()}
		{/key}
	{/if}

	<CreateDatabaseDialog bind:open={databaseOpen} {projectId} />
{:else if error}
	<h1 class="text-2xl font-bold sm:text-4xl">Project</h1>
	<div role="alert" class="mt-5 rounded-xl bg-err-bg px-6 py-4.5 text-err">
		{error}
	</div>
	<Button class="mt-4" variant="secondary" onclick={refresh}>Try again</Button>
{:else}
	<div role="status" class="space-y-6">
		<span class="sr-only">Loading…</span>
		<Skeleton class="h-15 w-80 max-w-full" />
		<Skeleton class="h-48 rounded-xl" />
	</div>
{/if}
