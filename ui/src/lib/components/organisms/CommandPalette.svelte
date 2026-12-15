<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		Activity,
		FolderKanban,
		Globe,
		Moon,
		Plus,
		Rocket,
		Server,
		Settings,
		Sun
	} from '@lucide/svelte'
	import * as Command from '#lib/components/ui/command/index.js'
	import type { ProjectSummary } from '#lib/mocks/projects.js'

	let {
		open = $bindable(false),
		projects = [],
		isDark = false,
		onToggleTheme,
		onNewProject
	}: {
		open: boolean
		projects?: ProjectSummary[]
		isDark?: boolean
		onToggleTheme: () => void
		onNewProject?: () => void
	} = $props()

	function handleKeydown(e: KeyboardEvent) {
		if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
			e.preventDefault()
			open = !open
		}
	}

	function navigate(href: string) {
		open = false
		goto(href)
	}
</script>

<svelte:window onkeydown={handleKeydown} />

<Command.Dialog bind:open>
	<Command.Input placeholder="Search projects, services, or jump to…" />
	<Command.List>
		<Command.Empty>No matching results.</Command.Empty>

		{#if projects.length > 0}
			<Command.Group heading="Projects">
				{#each projects as proj (proj.id)}
					<Command.Item
						value={`project ${proj.name} ${proj.description}`}
						onSelect={() => navigate(`/projects/${proj.id}`)}
					>
						<FolderKanban class="size-4 text-muted-foreground" />
						<span>{proj.name}</span>
						<span class="ml-auto text-xs text-muted-foreground">
							{proj.services.length} services
						</span>
					</Command.Item>
				{/each}
			</Command.Group>
			<Command.Separator />
		{/if}

		<Command.Group heading="Navigation">
			<Command.Item value="projects home" onSelect={() => navigate('/')}>
				<FolderKanban class="size-4 text-muted-foreground" />
				<span>Projects</span>
			</Command.Item>
			<Command.Item value="deployments" onSelect={() => navigate('/deployments')}>
				<Rocket class="size-4 text-muted-foreground" />
				<span>Deployments</span>
			</Command.Item>
			<Command.Item value="domains" onSelect={() => navigate('/domains')}>
				<Globe class="size-4 text-muted-foreground" />
				<span>Domains</span>
			</Command.Item>
			<Command.Item value="activity audit logs" onSelect={() => navigate('/activity')}>
				<Activity class="size-4 text-muted-foreground" />
				<span>Activity</span>
			</Command.Item>
			<Command.Item value="server system health" onSelect={() => navigate('/server')}>
				<Server class="size-4 text-muted-foreground" />
				<span>Server</span>
			</Command.Item>
			<Command.Item value="settings" onSelect={() => navigate('/settings')}>
				<Settings class="size-4 text-muted-foreground" />
				<span>Settings</span>
			</Command.Item>
		</Command.Group>

		<Command.Separator />

		<Command.Group heading="Actions">
			{#if onNewProject}
				<Command.Item
					value="new project create"
					onSelect={() => {
						open = false
						onNewProject()
					}}
				>
					<Plus class="size-4 text-muted-foreground" />
					<span>New project</span>
				</Command.Item>
			{/if}
			<Command.Item
				value="toggle theme dark light"
				onSelect={() => {
					open = false
					onToggleTheme()
				}}
			>
				{#if isDark}
					<Sun class="size-4 text-muted-foreground" />
					<span>Switch to light mode</span>
				{:else}
					<Moon class="size-4 text-muted-foreground" />
					<span>Switch to dark mode</span>
				{/if}
			</Command.Item>
		</Command.Group>
	</Command.List>
</Command.Dialog>
