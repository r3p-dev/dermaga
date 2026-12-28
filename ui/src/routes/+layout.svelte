<script lang="ts">
	import '../app.css'
	import { page } from '$app/state'
	import {
		getSession,
		getUpdates,
		listApps,
		listDatabases,
		listProjects,
		logout
	} from '#lib/api.js'
	import type {
		AppSummary,
		DatabaseSummary,
		ProjectSummary,
		SessionInfo
	} from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { ShieldAlert } from '@lucide/svelte'
	import AppSidebar from '#lib/components/organisms/AppSidebar.svelte'
	import TopBar, { type Crumb } from '#lib/components/organisms/TopBar.svelte'
	import CommandPalette from '#lib/components/organisms/CommandPalette.svelte'
	import ToastContainer from '#lib/components/molecules/ToastContainer.svelte'
	import { Button } from '#lib/components/ui/button/index.js'

	let { children } = $props()

	let session = $state<SessionInfo | null>(null)
	let projects = $state<ProjectSummary[]>([])
	let apps = $state<AppSummary[]>([])
	let databases = $state<DatabaseSummary[]>([])
	let loading = $state(true)
	let isDark = $state(false)
	let mobileMenuOpen = $state(false)
	let commandOpen = $state(false)
	let updateVersion = $state<string | null>(null)
	let dismissed2FABanner = $state(false)
	let panelDomain = $state('dermaga')

	let pathname = $derived(page.url.pathname)

	let crumbs = $derived.by<Crumb[]>(() => {
		if (pathname === '/') return [{ label: 'Projects' }]
		if (pathname.startsWith('/projects/')) {
			const id = pathname.split('/').filter(Boolean)[1] ?? 'project'
			const prj = projects.find((p) => p.id === id)
			return [{ label: 'Projects', href: '/' }, { label: prj?.name ?? id }]
		}
		if (pathname.startsWith('/apps/new')) {
			return [{ label: 'Projects', href: '/' }, { label: 'New app' }]
		}
		if (pathname.startsWith('/apps/')) {
			const parts = pathname.split('/').filter(Boolean)
			const id = parts[1] ?? 'app'
			const tail = parts[2]
			const app = apps.find((a) => a.id === id)
			const base: Crumb[] = [{ label: 'Projects', href: '/' }]
			if (app?.project_id) {
				base.push({
					label: app.project_name || 'Project',
					href: `/projects/${app.project_id}`
				})
			}
			base.push({ label: app?.name ?? id, href: `/apps/${id}` })
			if (tail)
				base.push({
					label:
						tail === 'jobs'
							? 'Scheduled'
							: tail.charAt(0).toUpperCase() + tail.slice(1)
				})
			return base
		}
		if (pathname.startsWith('/databases/')) {
			const [, id = '', tail] = pathname.split('/').filter(Boolean)
			const db = databases.find((d) => d.id === id)
			const base: Crumb[] = [{ label: 'Projects', href: '/' }]
			if (db) {
				base.push({
					label: db.project_name,
					href: `/projects/${db.project_id}`
				})
			}
			base.push({ label: db?.name ?? 'Database', href: `/databases/${id}` })
			if (tail)
				base.push({
					label:
						tail === 'jobs'
							? 'Scheduled'
							: tail.charAt(0).toUpperCase() + tail.slice(1)
				})
			return base
		}
		if (pathname.startsWith('/deployments/')) {
			const id = pathname.split('/').filter(Boolean)[1] ?? ''
			return [
				{ label: 'Deployments', href: '/deployments' },
				{ label: `#${id}` }
			]
		}
		if (pathname === '/deployments') return [{ label: 'Deployments' }]
		if (pathname === '/domains') return [{ label: 'Domains' }]
		if (pathname === '/activity') {
			return [{ label: 'Activity' }]
		}
		if (pathname === '/server') {
			return [{ label: 'Server' }]
		}
		if (pathname.startsWith('/settings')) {
			const parts = pathname.split('/').filter(Boolean)
			const sub = parts[1]
			const base: Crumb[] = [{ label: 'Settings', href: '/settings' }]
			if (sub) base.push({ label: sub.charAt(0).toUpperCase() + sub.slice(1) })
			return base
		}
		return [{ label: 'dermaga' }]
	})

	// An app or database created after the lists were loaded is missing from them: load that list
	// again, once per id.
	let refetchedFor = ''
	$effect(() => {
		const [first, id = ''] = pathname.split('/').filter(Boolean)
		if (!id || id === 'new' || !session?.authenticated) return
		if (refetchedFor === id) return
		if (first === 'databases' && !databases.some((d) => d.id === id)) {
			refetchedFor = id
			listDatabases()
				.then((res) => (databases = res.databases))
				.catch(() => {})
		} else if (first === 'apps' && !apps.some((a) => a.id === id)) {
			refetchedFor = id
			listApps()
				.then((res) => (apps = res.apps || []))
				.catch(() => {})
		}
	})

	let deployingCount = $derived(
		apps.filter((a) => {
			const st = a.last_deployment?.status?.toLowerCase() ?? ''
			return st === 'queued' || st === 'building' || st === 'deploying'
		}).length
	)

	async function refreshSession() {
		try {
			session = await getSession()
			if (session?.authenticated) {
				getUpdates()
					.then((u) => {
						if (u.available?.tag) {
							updateVersion = u.available.tag
						}
					})
					.catch(() => {})
				listProjects()
					.then((res) => {
						projects = res.projects || []
					})
					.catch(() => {})
				listDatabases()
					.then((res) => {
						databases = res.databases
					})
					.catch(() => {})
				listApps()
					.then((res) => {
						apps = res.apps || []
					})
					.catch(() => {})
			}
		} catch {
			session = null
		} finally {
			loading = false
		}
	}

	function toggleTheme() {
		isDark = !isDark
		if (isDark) {
			document.documentElement.classList.add('dark')
			localStorage.setItem('theme', 'dark')
		} else {
			document.documentElement.classList.remove('dark')
			localStorage.setItem('theme', 'light')
		}
	}

	async function handleLogout() {
		try {
			await logout()
			session = null
			window.location.href = '/login'
		} catch (err) {
			console.error('Logout error:', err)
		}
	}

	onMount(() => {
		panelDomain = window.location.host || 'dermaga'
		isDark = document.documentElement.classList.contains('dark')

		const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)')
		const handleMediaChange = (e: MediaQueryListEvent) => {
			if (!localStorage.getItem('theme')) {
				isDark = e.matches
				if (e.matches) {
					document.documentElement.classList.add('dark')
				} else {
					document.documentElement.classList.remove('dark')
				}
			}
		}
		mediaQuery.addEventListener('change', handleMediaChange)

		refreshSession()

		return () => mediaQuery.removeEventListener('change', handleMediaChange)
	})
</script>

{#if session?.authenticated}
	<div class="flex min-h-screen bg-background text-foreground">
		<AppSidebar
			{pathname}
			{panelDomain}
			{deployingCount}
			{updateVersion}
			{isDark}
			bind:mobileOpen={mobileMenuOpen}
			onOpenSearch={() => (commandOpen = true)}
			onToggleTheme={toggleTheme}
			onLogout={handleLogout}
		/>

		<div class="flex min-w-0 flex-1 flex-col">
			<TopBar {crumbs} onOpenMobileMenu={() => (mobileMenuOpen = true)} />

			<main class="w-full flex-1 px-4 py-6 md:px-7">
				{#if !session.totp_enabled && !dismissed2FABanner}
					<div
						role="alert"
						class="mb-5 flex flex-col gap-3 rounded-xl border border-border bg-card px-4 py-3 text-[13px] shadow-(--shadow-panel) sm:flex-row sm:items-center"
					>
						<div class="flex min-w-0 flex-1 items-start gap-3 sm:items-center">
							<span
								class="inline-flex size-7 shrink-0 items-center justify-center rounded-md bg-warn-bg text-warn"
							>
								<ShieldAlert class="size-4" />
							</span>
							<div class="min-w-0 flex-1">
								<span class="font-semibold text-foreground">
									Turn on two-factor sign-in.
								</span>
								<span class="text-fg2">
									Your panel is reachable at <span class="font-mono text-xs">
										{panelDomain}
									</span>. A second step keeps a leaked password from being
									enough.
								</span>
							</div>
						</div>
						<div class="flex shrink-0 items-center justify-end gap-2">
							<Button
								variant="ghost"
								size="sm"
								onclick={() => (dismissed2FABanner = true)}
							>
								Not now
							</Button>
							<Button size="sm" href="/settings/security">Enable 2FA</Button>
						</div>
					</div>
				{/if}

				{@render children()}
			</main>
		</div>
	</div>

	<CommandPalette
		bind:open={commandOpen}
		{projects}
		{apps}
		{isDark}
		onToggleTheme={toggleTheme}
	/>
	<ToastContainer />
{:else}
	<div class="flex min-h-screen flex-col bg-background text-foreground">
		<main class="flex flex-1 flex-col">
			{#if loading}
				<div
					class="flex flex-1 items-center justify-center text-[13px] text-muted-foreground"
				>
					Loading dermaga…
				</div>
			{:else}
				{@render children()}
			{/if}
		</main>
	</div>
{/if}
