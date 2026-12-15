<script lang="ts">
	import '../app.css'
	import { page } from '$app/state'
	import { getSession, getUpdates, logout } from '#lib/api.js'
	import type { SessionInfo } from '#lib/types/api.js'
	import { onMount } from 'svelte'
	import { ShieldAlert } from '@lucide/svelte'
	import AppSidebar from '#lib/components/organisms/AppSidebar.svelte'
	import TopBar, { type Crumb } from '#lib/components/organisms/TopBar.svelte'
	import CommandPalette from '#lib/components/organisms/CommandPalette.svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import { MOCK_PROJECTS } from '#lib/mocks/projects.js'

	let { children } = $props()

	let session = $state<SessionInfo | null>(null)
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
			const parts = pathname.split('/').filter(Boolean)
			const id = parts[1] ?? 'project'
			const tail = parts[2]
			const base: Crumb[] = [
				{ label: 'Projects', href: '/' },
				{ label: id, href: `/projects/${id}` }
			]
			if (tail) base.push({ label: tail.charAt(0).toUpperCase() + tail.slice(1) })
			return base
		}
		if (pathname.startsWith('/apps/new')) {
			return [
				{ label: 'Projects', href: '/' },
				{ label: 'New service' }
			]
		}
		if (pathname.startsWith('/apps/')) {
			const parts = pathname.split('/').filter(Boolean)
			const id = parts[1] ?? 'app'
			const tail = parts[2]
			const base: Crumb[] = [
				{ label: 'Projects', href: '/' },
				{ label: id, href: `/apps/${id}` }
			]
			if (tail) base.push({ label: tail.charAt(0).toUpperCase() + tail.slice(1) })
			return base
		}
		if (pathname.startsWith('/databases/')) {
			const parts = pathname.split('/').filter(Boolean)
			const id = parts[1] ?? 'database'
			const tail = parts[2]
			const base: Crumb[] = [
				{ label: 'Projects', href: '/' },
				{ label: id, href: `/databases/${id}` }
			]
			if (tail) base.push({ label: tail.charAt(0).toUpperCase() + tail.slice(1) })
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
		if (pathname === '/activity' || pathname === '/audit-logs') {
			return [{ label: 'Activity' }]
		}
		if (pathname === '/server' || pathname === '/system') {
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

	let deployingCount = $derived(
		MOCK_PROJECTS.filter((p) => p.status === 'deploying').length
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
			pinnedProjects={MOCK_PROJECTS}
			{updateVersion}
			{isDark}
			bind:mobileOpen={mobileMenuOpen}
			onOpenSearch={() => (commandOpen = true)}
			onToggleTheme={toggleTheme}
			onLogout={handleLogout}
		/>

		<div class="flex min-w-0 flex-1 flex-col">
			<TopBar
				{crumbs}
				onOpenMobileMenu={() => (mobileMenuOpen = true)}
			/>

			<main class="mx-auto w-full max-w-[1200px] flex-1 px-4 py-6 md:px-7">
				{#if !session.totp_enabled && !dismissed2FABanner}
					<div
						role="alert"
						class="mb-5 flex flex-wrap items-center gap-3 rounded-xl border border-border bg-card px-4 py-3 text-[13px] shadow-(--shadow-panel)"
					>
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
								Your panel is reachable at <span class="font-mono text-xs">{panelDomain}</span>.
								A second step keeps a leaked password from being enough.
							</span>
						</div>
						<div class="flex items-center gap-2">
							<Button
								variant="ghost"
								size="sm"
								onclick={() => (dismissed2FABanner = true)}
							>
								Not now
							</Button>
							<Button size="sm" href="/settings/security">
								Enable 2FA
							</Button>
						</div>
					</div>
				{/if}

				{@render children()}
			</main>
		</div>
	</div>

	<CommandPalette
		bind:open={commandOpen}
		projects={MOCK_PROJECTS}
		{isDark}
		onToggleTheme={toggleTheme}
	/>
{:else}
	<div class="flex min-h-screen flex-col bg-background text-foreground">
		<main class="flex flex-1 flex-col">
			{#if loading}
				<div class="flex flex-1 items-center justify-center text-[13px] text-muted-foreground">
					Loading dermaga…
				</div>
			{:else}
				{@render children()}
			{/if}
		</main>
	</div>
{/if}
