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
	import type { AppSummary, ProjectSummary } from '#lib/types/api.js'

	let {
		open = $bindable(false),
		projects = [],
		apps = [],
		isDark = false,
		onToggleTheme
	}: {
		open: boolean
		projects?: ProjectSummary[]
		apps?: AppSummary[]
		isDark?: boolean
		onToggleTheme: () => void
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
	<Command.Input placeholder="Search projects, apps, or jump to…" />
	<Command.List>
		<Command.Empty>No matching results.</Command.Empty>

		{#if projects.length > 0}
			<Command.Group heading="Projects">
				{#each projects as project (project.id)}
					<Command.Item
						value={`project ${project.name}`}
						onSelect={() => navigate(`/projects/${project.id}`)}
					>
						<FolderKanban class="size-4 text-muted-foreground" />
						<span>{project.name}</span>
						<span class="ml-auto text-xs text-muted-foreground">
							{project.app_count}
							{project.app_count === 1 ? 'app' : 'apps'}
						</span>
					</Command.Item>
				{/each}
			</Command.Group>
			<Command.Separator />
		{/if}

		{#if apps.length > 0}
			<Command.Group heading="Apps">
				{#each apps as app (app.id)}
					<Command.Item
						value={`app ${app.name} ${app.primary_domain || ''}`}
						onSelect={() => navigate(`/apps/${app.id}`)}
					>
						<FolderKanban class="size-4 text-muted-foreground" />
						<span>{app.name}</span>
						{#if app.primary_domain}
							<span class="ml-auto text-xs text-muted-foreground">
								{app.primary_domain}
							</span>
						{/if}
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
			<Command.Item
				value="deployments"
				onSelect={() => navigate('/deployments')}
			>
				<Rocket class="size-4 text-muted-foreground" />
				<span>Deployments</span>
			</Command.Item>
			<Command.Item value="domains" onSelect={() => navigate('/domains')}>
				<Globe class="size-4 text-muted-foreground" />
				<span>Domains</span>
			</Command.Item>
			<Command.Item
				value="activity audit logs"
				onSelect={() => navigate('/activity')}
			>
				<Activity class="size-4 text-muted-foreground" />
				<span>Activity</span>
			</Command.Item>
			<Command.Item
				value="server system health"
				onSelect={() => navigate('/server')}
			>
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
			<Command.Item
				value="new app create"
				onSelect={() => navigate('/apps/new')}
			>
				<Plus class="size-4 text-muted-foreground" />
				<span>New app</span>
			</Command.Item>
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
