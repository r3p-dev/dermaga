<script lang="ts">
	import { goto } from '$app/navigation'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import * as Command from '#lib/components/ui/command/index.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { Button } from '#lib/components/ui/button/index.js'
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
		['/settings/defaults', 'New app defaults', 'memory limits'],
		['/settings/checks', 'Automatic checks', 'health security updates'],
		['/settings/alerts', 'Alerts', 'notifications email chat webhook'],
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

		{#each apps as app (app.id)}
			<Command.Item
				value={`app ${app.name} ${app.primary_domain} ${app.id}`}
				onSelect={() => navigate(`/apps/${app.id}`)}
			>
				<Icon name={app.internal_only ? 'box' : 'globe'} />
				<span class="min-w-0 truncate">
					{app.primary_domain || app.display_name}
				</span>
				{@render kind('App')}
			</Command.Item>
		{/each}

		{#each databases as db (db.id)}
			<Command.Item
				value={`database ${db.name} ${db.project_name} ${db.id}`}
				onSelect={() => navigate(`/databases/${db.id}`)}
			>
				<Icon name="database" />
				<span class="min-w-0 truncate">
					{db.name}{databases.some((d) => d.id !== db.id && d.name === db.name)
						? ` in ${db.project_name}`
						: ''}
				</span>
				{@render kind('Database')}
			</Command.Item>
		{/each}

		{#each projects as project (project.id)}
			<Command.Item
				value={`project ${project.name} ${project.id}`}
				onSelect={() => navigate(`/projects/${project.id}`)}
			>
				<Icon name="folder" />
				<span class="min-w-0 truncate">{project.name}</span>
				{@render kind('Project')}
			</Command.Item>
		{/each}

		{#each NAV as item (item.href)}
			<Command.Item
				value={`page ${item.label}`}
				onSelect={() => navigate(item.href)}
			>
				<Icon name={item.icon} />
				<span>{item.label}</span>{@render kind('Page')}
			</Command.Item>
		{/each}

		{#each SETTINGS as [href, label, words] (href)}
			<Command.Item
				value={`setting ${label} ${words}`}
				onSelect={() => navigate(href)}
			>
				<Icon name="sliders" />
				<span>{label}</span>{@render kind('Setting')}
			</Command.Item>
		{/each}

		<Command.Item
			value="add an app new create"
			onSelect={() => navigate('/apps/new')}
		>
			<Icon name="plus" />
			<span>Add an app</span>{@render kind('Action')}
		</Command.Item>
		<Command.Item
			value="switch theme dark light mode"
			onSelect={() => {
				open = false
				onToggleTheme()
			}}
		>
			<Icon name="moon" />
			<span>
				{isDark ? 'Switch to light mode' : 'Switch to dark mode'}
			</span>{@render kind('Action')}
		</Command.Item>
	</Command.List>
	<Dialog.Footer class="mt-6.5">
		<Button variant="secondary" onclick={() => (open = false)}>Close</Button>
	</Dialog.Footer>
</Command.Dialog>
