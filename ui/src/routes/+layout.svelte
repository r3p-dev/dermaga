<script lang="ts">
	import '../app.css'
	import { goto } from '$app/navigation'
	import { page } from '$app/state'
	import { logout } from '#lib/api.js'
	import {
		loadApps,
		loadDatabases,
		loadProjects,
		loadSession,
		loadUpdate,
		shell,
		type Crumb
	} from '#lib/shell.svelte.js'
	import { watchNotifications } from '#lib/notifications.svelte.js'
	import { onMount } from 'svelte'
	import { MediaQuery } from 'svelte/reactivity'
	import AppSidebar from '#lib/components/organisms/AppSidebar.svelte'
	import CommandPalette from '#lib/components/organisms/CommandPalette.svelte'
	import NotificationBell from '#lib/components/organisms/NotificationBell.svelte'
	import PhoneBar from '#lib/components/organisms/PhoneBar.svelte'
	import OfflineNotice from '#lib/components/molecules/OfflineNotice.svelte'
	import ToastContainer from '#lib/components/molecules/ToastContainer.svelte'
	import Icon from '#lib/components/atoms/Icon.svelte'
	import * as Breadcrumb from '#lib/components/ui/breadcrumb/index.js'

	let { children } = $props()

	let loading = $state(true)
	let unreachable = $state(false)
	let isDark = $state(false)
	let searchOpen = $state(false)

	const phone = new MediaQuery('width < 40rem')
	const desktop = new MediaQuery('width >= 64rem')

	let session = $derived(shell.session)
	let pathname = $derived(page.url.pathname)
	// Sign-in pages stand alone, also for someone who is signed in.
	let bare = $derived(pathname === '/login' || pathname === '/two-factor')

	let crumbs = $derived.by<Crumb[]>(() => {
		if (pathname.startsWith('/projects/')) {
			const id = pathname.split('/').filter(Boolean)[1] ?? 'project'
			const prj = shell.projects.find((p) => p.id === id)
			return [
				{ label: 'Projects', href: '/projects' },
				{ label: prj?.name ?? id }
			]
		}
		if (pathname.startsWith('/apps/new')) {
			return []
		}
		if (pathname.startsWith('/apps/')) {
			const parts = pathname.split('/').filter(Boolean)
			const id = parts[1] ?? 'app'
			const app = shell.apps.find((a) => a.id === id)
			const base: Crumb[] = [{ label: 'Projects', href: '/projects' }]
			if (app?.project_id) {
				base.push({
					label: app.project_name || 'Project',
					href: `/projects/${app.project_id}`
				})
			}
			base.push({ label: app?.name ?? 'App' })
			return base
		}
		if (pathname.startsWith('/databases/')) {
			const [, id = '', tail] = pathname.split('/').filter(Boolean)
			const db = shell.databases.find((d) => d.id === id)
			const base: Crumb[] = [{ label: 'Projects', href: '/projects' }]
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
			// The page knows which app it is about.
			return shell.crumbs
		}
		if (pathname.startsWith('/settings')) {
			const parts = pathname.split('/').filter(Boolean)
			const sub = parts[1]
			const base: Crumb[] = [{ label: 'Settings', href: '/settings' }]
			if (sub)
				base.push({
					label:
						sub === 'github'
							? 'GitHub'
							: sub.charAt(0).toUpperCase() + sub.slice(1)
				})
			return base
		}
		return []
	})

	// A phone has one link back instead of the path.
	let back = $derived(crumbs.slice(0, -1).findLast((c) => c.href))

	// An app or database created after the lists were loaded is missing from them: load that list
	// again, once per id.
	let refetchedFor = ''
	$effect(() => {
		const [first, id = ''] = pathname.split('/').filter(Boolean)
		if (!id || id === 'new' || !session?.authenticated) return
		if (refetchedFor === id) return
		if (first === 'databases' && !shell.databases.some((d) => d.id === id)) {
			refetchedFor = id
			loadDatabases().catch(() => {})
		} else if (first === 'apps' && !shell.apps.some((a) => a.id === id)) {
			refetchedFor = id
			loadApps().catch(() => {})
		} else if (
			first === 'projects' &&
			!shell.projects.some((p) => p.id === id)
		) {
			refetchedFor = id
			loadProjects().catch(() => {})
		}
	})

	async function start() {
		unreachable = false
		try {
			await loadSession()
			if (shell.session?.authenticated) {
				for (const load of [loadUpdate, loadProjects, loadDatabases, loadApps])
					load().catch(() => {})
			} else if (pathname !== '/login') {
				window.location.href = '/login'
			}
		} catch {
			unreachable = true
		} finally {
			loading = false
		}
	}

	$effect(() => {
		if (session?.authenticated) return watchNotifications()
	})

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
			window.location.href = '/login'
		} catch (err) {
			console.error('Logout error:', err)
		}
	}

	// "n" adds an app from Home and Projects.
	function handleShortcut(e: KeyboardEvent) {
		if (e.key.toLowerCase() !== 'n' || e.metaKey || e.ctrlKey || e.altKey)
			return
		if (pathname !== '/' && pathname !== '/projects') return
		const target = e.target as HTMLElement | null
		if (target?.closest('input, textarea, [role="dialog"], [role="menu"]'))
			return
		e.preventDefault()
		goto('/apps/new')
	}

	onMount(() => {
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

		start()

		return () => mediaQuery.removeEventListener('change', handleMediaChange)
	})
</script>

<svelte:window onkeydown={handleShortcut} />

{#if bare || !session?.authenticated}
	<main class="flex min-h-dvh flex-col">
		{#if loading}
			<div
				role="status"
				class="flex flex-1 items-center justify-center text-muted-foreground"
			>
				Loading…
			</div>
		{:else if unreachable}
			<div class="mx-auto w-full max-w-2xl p-6 pt-20">
				<OfflineNotice since={null} onRetry={start} />
			</div>
		{:else if bare}
			{@render children()}
		{/if}
	</main>
	<ToastContainer />
{:else}
	<div class="flex min-h-dvh max-sm:flex-col">
		{#if phone.current}
			<header
				class="flex h-15 shrink-0 items-center justify-between pr-2 pl-4.5"
			>
				{#if back}
					<a
						href={back.href}
						class="-ml-2.5 flex h-11 min-w-0 items-center gap-2 rounded-md px-2 text-sm font-semibold text-accent-text"
					>
						<Icon name="chevron-left" class="size-5" />
						<span class="sr-only">Back to</span>
						<span class="truncate">{back.label}</span>
					</a>
				{:else}
					<a href="/" class="-ml-1.5 rounded-sm px-1.5 py-2">
						<img src="/logo.svg" alt="dermaga" class="h-7 w-8 object-contain" />
					</a>
				{/if}
				<NotificationBell phone />
			</header>
		{:else}
			<AppSidebar
				{pathname}
				rail={!desktop.current}
				{isDark}
				onOpenSearch={() => (searchOpen = true)}
				onToggleTheme={toggleTheme}
				onLogout={handleLogout}
			/>
		{/if}

		<main
			class="min-w-0 flex-1 px-4.5 pt-1.5 pb-6 sm:p-8 lg:px-12 lg:pt-9 lg:pb-14"
		>
			{#if crumbs.length > 1 && !phone.current}
				<Breadcrumb.Root class="mb-3.5">
					<Breadcrumb.List>
						{#each crumbs as crumb, idx (idx)}
							{#if idx > 0}
								<Breadcrumb.Separator />
							{/if}
							<Breadcrumb.Item class="min-w-0">
								{#if idx === crumbs.length - 1 || !crumb.href}
									<Breadcrumb.Page class="truncate font-medium text-foreground">
										{crumb.label}
									</Breadcrumb.Page>
								{:else}
									<Breadcrumb.Link
										href={crumb.href}
										class="truncate rounded-sm font-medium max-sm:py-3"
									>
										{crumb.label}
									</Breadcrumb.Link>
								{/if}
							</Breadcrumb.Item>
						{/each}
					</Breadcrumb.List>
				</Breadcrumb.Root>
			{/if}

			{@render children()}
		</main>

		{#if phone.current}
			<PhoneBar
				{pathname}
				{isDark}
				onOpenSearch={() => (searchOpen = true)}
				onToggleTheme={toggleTheme}
				onLogout={handleLogout}
			/>
		{/if}
	</div>

	<CommandPalette
		bind:open={searchOpen}
		projects={shell.projects}
		apps={shell.apps}
		databases={shell.databases}
		{isDark}
		onToggleTheme={toggleTheme}
	/>
	<ToastContainer />
{/if}
