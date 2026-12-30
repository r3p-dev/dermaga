<script lang="ts">
	import { page } from '$app/state'
	import { appWorkspace } from '#lib/app.js'

	let { children } = $props()
	const workspace = appWorkspace()
	let pages = $derived([
		[`${workspace.base}/advanced`, 'How it runs'],
		[`${workspace.base}/advanced/protection`, 'Visitor protection'],
		[`${workspace.base}/advanced/danger`, 'Stop, move or delete']
	])
	let path = $derived(page.url.pathname.replace(/\/$/, ''))
</script>

<nav
	aria-label="Advanced"
	class="mt-5.5 inline-flex max-w-full gap-1 overflow-x-auto rounded-[12px] bg-secondary p-1"
>
	{#each pages as [href, label] (href)}
		<a
			{href}
			aria-current={path === href ? 'page' : undefined}
			class="flex h-9 shrink-0 items-center rounded-sm px-4 text-sm font-semibold text-fg2 focus-visible:-outline-offset-3 aria-[current=page]:bg-background aria-[current=page]:text-foreground aria-[current=page]:shadow-sm max-sm:h-11"
		>
			{label}
		</a>
	{/each}
</nav>
<!-- The settings page starts with other fields when an app is opened or closed for visitors. -->
{#key workspace.app.internal_only}
	<div>{@render children()}</div>
{/key}
