<script lang="ts">
	import { goto } from '$app/navigation'
	import {
		Box,
		Database,
		Folder,
		Moon,
		Plus,
		SlidersHorizontal,
		Sun
	} from '@lucide/svelte'
	import * as Command from '#lib/components/ui/command/index.js'
	import { NAV } from '#lib/nav.js'
	import type {
		AppSummary,
		DatabaseSummary,
		ProjectSummary
	} from '#lib/types/api.js'

	let {
		open = $bindable(false),
		projects = [],
		apps = [],
		databases = [],
		isDark = false,
		onToggleTheme
	}: {
		open: boolean
		projects?: ProjectSummary[]
		apps?: AppSummary[]
		databases?: DatabaseSummary[]
		isDark?: boolean
		onToggleTheme: () => void
	} = $props()

	const SETTINGS = [
		['/settings/security', 'Two-step sign-in', 'password 2fa code phone'],
		['/settings/sessions', 'Signed-in devices', 'sessions log out'],
		['/settings/github', 'GitHub', 'repository code connect'],
		['/settings/defaults', 'Defaults', 'memory limits'],
		['/settings/health', 'Server health', 'checks doctor'],
		['/settings/updates', 'dermaga updates', 'version upgrade']
	] as const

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

{#snippet kind(text: string)}
	<span class="ml-auto pl-3 font-normal text-muted-foreground">{text}</span>
{/snippet}

<Command.Dialog bind:open>
	<Command.Input
		aria-label="Search"
		placeholder="Type a name, an address or a setting"
	/>
	<Command.List>
		<Command.Empty class="text-fg2">
			Nothing has that name. Try a shorter word.
		</Command.Empty>

		{#if apps.length > 0}
			<Command.Group heading="Apps">
				{#each apps as app (app.id)}
					<Command.Item
						value={`app ${app.name} ${app.primary_domain} ${app.id}`}
						onSelect={() => navigate(`/apps/${app.id}`)}
					>
						<Box />
						<span class="min-w-0 truncate">
							{app.primary_domain || app.name}
						</span>
						{@render kind(app.primary_domain ? app.name : 'App')}
					</Command.Item>
				{/each}
			</Command.Group>
		{/if}

		{#if databases.length > 0}
			<Command.Group heading="Databases">
				{#each databases as db (db.id)}
					<Command.Item
						value={`database ${db.name} ${db.project_name} ${db.id}`}
						onSelect={() => navigate(`/databases/${db.id}`)}
					>
						<Database />
						<span class="min-w-0 truncate">{db.name}</span>
						{@render kind(db.project_name)}
					</Command.Item>
				{/each}
			</Command.Group>
		{/if}

		{#if projects.length > 0}
			<Command.Group heading="Projects">
				{#each projects as project (project.id)}
					<Command.Item
						value={`project ${project.name} ${project.id}`}
						onSelect={() => navigate(`/projects/${project.id}`)}
					>
						<Folder />
						<span class="min-w-0 truncate">{project.name}</span>
						{@render kind('Project')}
					</Command.Item>
				{/each}
			</Command.Group>
		{/if}

		<Command.Group heading="Pages">
			{#each NAV as item (item.href)}
				<Command.Item
					value={`page ${item.label}`}
					onSelect={() => navigate(item.href)}
				>
					<item.icon />
					<span>{item.label}</span>
				</Command.Item>
			{/each}
		</Command.Group>

		<Command.Group heading="Settings">
			{#each SETTINGS as [href, label, words] (href)}
				<Command.Item
					value={`setting ${label} ${words}`}
					onSelect={() => navigate(href)}
				>
					<SlidersHorizontal />
					<span>{label}</span>
				</Command.Item>
			{/each}
		</Command.Group>

		<Command.Group heading="Actions">
			<Command.Item
				value="add an app new create"
				onSelect={() => navigate('/apps/new')}
			>
				<Plus />
				<span>Add an app</span>
			</Command.Item>
			<Command.Item
				value="switch theme dark light mode"
				onSelect={() => {
					open = false
					onToggleTheme()
				}}
			>
				{#if isDark}<Sun />{:else}<Moon />{/if}
				<span>{isDark ? 'Switch to light mode' : 'Switch to dark mode'}</span>
			</Command.Item>
		</Command.Group>
	</Command.List>
</Command.Dialog>
