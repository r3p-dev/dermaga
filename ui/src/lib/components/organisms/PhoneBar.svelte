<script lang="ts">
	import Icon from '#lib/components/atoms/Icon.svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import * as Dialog from '#lib/components/ui/dialog/index.js'
	import { NAV } from '#lib/nav.js'

	let {
		pathname,
		isDark = false,
		onOpenSearch,
		onToggleTheme,
		onLogout
	}: {
		pathname: string
		isDark: boolean
		onOpenSearch: () => void
		onToggleTheme: () => void
		onLogout: () => void
	} = $props()

	let moreOpen = $state(false)
	let addOpen = $state(false)

	const isAdd = (path: string) => path === '/apps/new'

	const inBar = (href: string) => NAV.find((item) => item.href === href)!
	const BAR = [
		inBar('/'),
		inBar('/projects'),
		{ href: '/apps/new', label: 'Add', icon: 'plus' as const, active: isAdd },
		inBar('/server')
	]
	const ADD = [
		['github', 'code', 'My website or app'],
		['image', 'box', 'A ready-made app'],
		['database', 'database', 'A database']
	] as const
	// Added from the page of a project, the new part belongs to that project.
	let project = $derived(pathname.match(/^\/projects\/([^/]+)/)?.[1])
	const MORE = NAV.filter((item) => !BAR.some((b) => b.href === item.href))

	// The wizard lives under /apps, which is also Projects: only "Add" is current there.
	let current = $derived(
		(
			BAR.find((i) => i.href === '/apps/new' && i.active(pathname)) ??
			BAR.find((i) => i.active(pathname))
		)?.href
	)

	const ITEM =
		'flex h-19.75 flex-1 flex-col items-center gap-0.75 pt-2.5 text-xs font-semibold focus-visible:-outline-offset-3'
	const ROW =
		'flex min-h-12.5 w-full items-center gap-2.5 rounded-sm px-3 text-left font-medium text-foreground hover:bg-hover'

	function choose(action: () => void) {
		moreOpen = false
		action()
	}
</script>

<nav
	aria-label="Main"
	class="sticky bottom-0 z-30 flex border-t border-border bg-background pb-[env(safe-area-inset-bottom)]"
>
	{#each BAR as item (item.href)}
		{@const look = [
			ITEM,
			current === item.href ? 'text-accent-text' : 'text-muted-foreground'
		]}
		{#if item.label === 'Add'}
			<button
				type="button"
				onclick={() => (addOpen = true)}
				aria-haspopup="dialog"
				class={look}
			>
				<Icon name={item.icon} class="size-6" />
				{item.label}
			</button>
		{:else}
			<a
				href={item.href}
				aria-current={current === item.href ? 'page' : undefined}
				class={look}
			>
				<Icon name={item.icon} class="size-6" />
				{item.label}
			</a>
		{/if}
	{/each}
	<button
		type="button"
		onclick={() => (moreOpen = true)}
		aria-haspopup="dialog"
		class={[ITEM, !current ? 'text-accent-text' : 'text-muted-foreground']}
	>
		<Icon name="menu" class="size-6" />
		More
	</button>
</nav>

<Dialog.Root bind:open={addOpen}>
	<Dialog.Content>
		<Dialog.Title>What do you want to put online?</Dialog.Title>
		<nav aria-label="Add" class="-mt-2.5 flex flex-col">
			{#each ADD as [what, icon, label] (what)}
				<a
					href={`/apps/new?what=${what}${project ? `&project=${project}` : ''}`}
					onclick={() => (addOpen = false)}
					class={ROW}
				>
					<Icon name={icon} class="size-5.25 text-muted-foreground" />
					{label}
				</a>
			{/each}
		</nav>
		<Dialog.Footer>
			<Button variant="secondary" onclick={() => (addOpen = false)}>
				Cancel
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={moreOpen}>
	<Dialog.Content>
		<Dialog.Title>More</Dialog.Title>
		<nav aria-label="More pages" class="-mt-2.5 flex flex-col">
			{#each MORE as item (item.href)}
				<a
					href={item.href}
					onclick={() => (moreOpen = false)}
					aria-current={item.active(pathname) ? 'page' : undefined}
					class={[ROW, item.active(pathname) && 'text-accent-text']}
				>
					<Icon name={item.icon} class="size-5.25 text-muted-foreground" />
					{item.label}
				</a>
			{/each}
			<button type="button" class={ROW} onclick={() => choose(onOpenSearch)}>
				<Icon name="search" class="size-5.25 text-muted-foreground" />
				Search
			</button>
			<button type="button" class={ROW} onclick={onToggleTheme}>
				<Icon name="moon" class="size-5.25 text-muted-foreground" />
				{isDark ? 'Switch to light mode' : 'Switch to dark mode'}
			</button>
			<button type="button" class={ROW} onclick={() => choose(onLogout)}>
				<Icon name="sign-out" class="size-5.25 text-muted-foreground" />
				Sign out
			</button>
		</nav>
		<Dialog.Footer>
			<Button variant="secondary" onclick={() => (moreOpen = false)}>
				Close
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
