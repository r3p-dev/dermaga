<script lang="ts">
	import { page } from '$app/state'
	import TabNav, { type TabItem } from '#lib/components/molecules/TabNav.svelte'

	let { children } = $props()

	let pathname = $derived(page.url.pathname)

	const tabs: TabItem[] = [
		{ label: 'General', href: '/settings' },
		{ label: 'Security', href: '/settings/security' },
		{ label: 'Sessions', href: '/settings/sessions' },
		{ label: 'GitHub', href: '/settings/github' },
		{ label: 'Defaults', href: '/settings/defaults' },
		{ label: 'Health', href: '/settings/health' },
		{ label: 'Updates', href: '/settings/updates' }
	]

	let activeTab = $derived.by(() => {
		if (pathname.startsWith('/settings/security')) return '/settings/security'
		if (pathname.startsWith('/settings/sessions')) return '/settings/sessions'
		if (pathname.startsWith('/settings/github')) return '/settings/github'
		if (pathname.startsWith('/settings/defaults')) return '/settings/defaults'
		if (pathname.startsWith('/settings/health')) return '/settings/health'
		if (pathname.startsWith('/settings/updates')) return '/settings/updates'
		return '/settings'
	})
</script>

<svelte:head>
	<title>Settings &bull; dermaga</title>
</svelte:head>

<div class="space-y-6">
	<div class="space-y-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-[-0.02em] text-foreground">
				Settings
			</h1>
			<p class="mt-0.5 text-[13px] text-muted-foreground">
				Panel access, GitHub App integration, server defaults, and updates.
			</p>
		</div>

		<TabNav
			items={tabs}
			activeValue={activeTab}
			ariaLabel="Settings sections"
		/>
	</div>

	{@render children()}
</div>
