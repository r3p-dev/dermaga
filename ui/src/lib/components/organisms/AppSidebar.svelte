<script lang="ts">
	import {
		Activity,
		ArrowUpCircle,
		FolderKanban,
		Globe,
		LogOut,
		Moon,
		Rocket,
		Server,
		Settings,
		Sun
	} from '@lucide/svelte'
	import NavItem from '../molecules/NavItem.svelte'
	import SearchTrigger from '../molecules/SearchTrigger.svelte'
	import ProjectDot from '../atoms/ProjectDot.svelte'
	import * as Sheet from '#lib/components/ui/sheet/index.js'
	import type { ProjectSummary } from '#lib/mocks/projects.js'

	let {
		pathname,
		panelDomain = 'dermaga',
		deployingCount = 0,
		pinnedProjects = [],
		updateVersion = null,
		isDark = false,
		mobileOpen = $bindable(false),
		onOpenSearch,
		onToggleTheme,
		onLogout
	}: {
		pathname: string
		panelDomain?: string
		deployingCount?: number
		pinnedProjects?: ProjectSummary[]
		updateVersion?: string | null
		isDark: boolean
		mobileOpen?: boolean
		onOpenSearch: () => void
		onToggleTheme: () => void
		onLogout: () => void
	} = $props()

	let isProjectsActive = $derived(
		pathname === '/' || pathname.startsWith('/projects')
	)
	let isDeploymentsActive = $derived(pathname.startsWith('/deployments'))
	let isDomainsActive = $derived(pathname === '/domains')
	let isActivityActive = $derived(
		pathname === '/activity' || pathname === '/audit-logs'
	)
	let isServerActive = $derived(
		pathname === '/server' || pathname === '/system'
	)
	let isSettingsActive = $derived(pathname.startsWith('/settings'))

	function closeMobile() {
		mobileOpen = false
	}
</script>

{#snippet sidebarBody()}
	<div class="flex h-full flex-col bg-sidebar px-3 py-3.5 text-sidebar-foreground">
		<a
			href="/"
			onclick={closeMobile}
			class="flex items-center gap-2.5 px-1.5 pb-3.5 text-foreground transition hover:opacity-85"
		>
			<img src="/logo.svg" alt="dermaga" class="h-[23px] w-[26px] shrink-0 object-contain" />
			<span class="flex min-w-0 flex-col leading-tight">
				<span class="text-sm font-semibold tracking-tight">dermaga</span>
				<span class="truncate text-[11.5px] text-muted-foreground">{panelDomain}</span>
			</span>
		</a>

		<SearchTrigger
			onclick={() => {
				closeMobile()
				onOpenSearch()
			}}
			class="mb-3.5"
		/>

		<div class="flex-1 overflow-y-auto pr-0.5">
			<nav aria-label="Main" class="flex flex-col gap-0.5">
				<NavItem
					href="/"
					label="Projects"
					active={isProjectsActive}
					onclick={closeMobile}
				>
					{#snippet icon()}
						<FolderKanban class="size-4" />
					{/snippet}
				</NavItem>
				<NavItem
					href="/deployments"
					label="Deployments"
					active={isDeploymentsActive}
					badge={deployingCount > 0 ? deployingCount : undefined}
					badgeTone="warn"
					onclick={closeMobile}
				>
					{#snippet icon()}
						<Rocket class="size-4" />
					{/snippet}
				</NavItem>
				<NavItem
					href="/domains"
					label="Domains"
					active={isDomainsActive}
					onclick={closeMobile}
				>
					{#snippet icon()}
						<Globe class="size-4" />
					{/snippet}
				</NavItem>
				<NavItem
					href="/activity"
					label="Activity"
					active={isActivityActive}
					onclick={closeMobile}
				>
					{#snippet icon()}
						<Activity class="size-4" />
					{/snippet}
				</NavItem>
			</nav>

			<div class="mt-5 mb-1.5 px-1.5">
				<span class="text-[11px] font-semibold tracking-[0.06em] text-muted-foreground uppercase">
					Server
				</span>
			</div>
			<nav aria-label="Server" class="flex flex-col gap-0.5">
				<NavItem
					href="/server"
					label="Server"
					active={isServerActive}
					onclick={closeMobile}
				>
					{#snippet icon()}
						<Server class="size-4" />
					{/snippet}
				</NavItem>
				<NavItem
					href="/settings"
					label="Settings"
					active={isSettingsActive}
					onclick={closeMobile}
				>
					{#snippet icon()}
						<Settings class="size-4" />
					{/snippet}
				</NavItem>
			</nav>

			{#if pinnedProjects.length > 0}
				<div class="mt-5 mb-1.5 px-1.5">
					<span class="text-[11px] font-semibold tracking-[0.06em] text-muted-foreground uppercase">
						Projects
					</span>
				</div>
				<nav aria-label="Pinned projects" class="flex flex-col gap-0.5">
					{#each pinnedProjects as proj (proj.id)}
						<a
							href={`/projects/${proj.id}`}
							onclick={closeMobile}
							class="flex h-[30px] items-center gap-2.5 rounded-md px-2.5 text-[13px] text-fg2 transition hover:bg-hover hover:text-foreground {pathname.startsWith(`/projects/${proj.id}`) ? 'bg-hover font-medium text-foreground' : ''}"
						>
							<ProjectDot color={proj.color} />
							<span class="truncate">{proj.name}</span>
						</a>
					{/each}
				</nav>
			{/if}
		</div>

		<div class="mt-auto flex flex-col gap-2.5 pt-3">
			{#if updateVersion}
				<a
					href="/settings/updates"
					onclick={closeMobile}
					class="flex items-start gap-2.5 rounded-[10px] border border-border bg-card p-2.5 text-foreground transition hover:bg-hover"
				>
					<ArrowUpCircle class="mt-0.5 size-4 shrink-0 text-accent-text" />
					<span class="flex min-w-0 flex-col">
						<span class="truncate text-[12.5px] font-medium">
							dermaga {updateVersion} is available
						</span>
						<span class="text-xs text-muted-foreground">
							Backup first, then update
						</span>
					</span>
				</a>
			{/if}

			<div class="flex items-center gap-2.5 px-1 pt-1">
				<span
					class="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-accent-soft text-xs font-semibold text-accent-text"
				>
					A
				</span>
				<span class="flex min-w-0 flex-1 flex-col leading-tight">
					<span class="truncate text-[13px] font-medium text-foreground">admin</span>
					<span class="truncate text-[11.5px] text-muted-foreground">Administrator</span>
				</span>
				<button
					type="button"
					onclick={onToggleTheme}
					aria-label={isDark ? 'Switch to light mode' : 'Switch to dark mode'}
					class="inline-flex size-[30px] shrink-0 items-center justify-center rounded-md text-fg2 transition hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
				>
					{#if isDark}
						<Sun class="size-4" />
					{:else}
						<Moon class="size-4" />
					{/if}
				</button>
				<button
					type="button"
					onclick={onLogout}
					aria-label="Log out"
					class="inline-flex size-[30px] shrink-0 items-center justify-center rounded-md text-fg2 transition hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
				>
					<LogOut class="size-4" />
				</button>
			</div>
		</div>
	</div>
{/snippet}

<!-- Desktop persistent left sidebar -->
<aside
	aria-label="Sidebar"
	class="hidden w-[240px] shrink-0 border-r border-sidebar-border md:sticky md:top-0 md:block md:h-screen"
>
	{@render sidebarBody()}
</aside>

<!-- Mobile / Tablet slide-over Sheet -->
<Sheet.Root bind:open={mobileOpen}>
	<Sheet.Content side="left" class="w-[260px] p-0">
		{@render sidebarBody()}
	</Sheet.Content>
</Sheet.Root>
