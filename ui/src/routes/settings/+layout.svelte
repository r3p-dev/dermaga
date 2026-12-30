<script lang="ts">
	import { page } from '$app/state'
	import TabNav, { type TabItem } from '#lib/components/molecules/TabNav.svelte'
	import PageHeader from '#lib/components/PageHeader.svelte'

	let { children } = $props()

	const tabs: TabItem[] = [
		{ label: 'General', href: '/settings' },
		{ label: 'Password & security', href: '/settings/security' },
		{ label: 'Signed-in devices', href: '/settings/sessions' },
		{ label: 'GitHub', href: '/settings/github' },
		{ label: 'New app defaults', href: '/settings/defaults' },
		{ label: 'Automatic checks', href: '/settings/checks' },
		{ label: 'Alerts', href: '/settings/alerts' },
		{ label: 'Updates', href: '/settings/updates' }
	]
	let active = $derived(
		tabs.findLast(({ href }) => page.url.pathname.startsWith(href!))?.href ??
			'/settings'
	)
</script>

<svelte:head>
	<title>Settings &bull; dermaga</title>
</svelte:head>

<PageHeader title="Settings" />
<TabNav items={tabs} activeValue={active} ariaLabel="Settings" class="mt-6" />
<div class="max-w-245">{@render children()}</div>
