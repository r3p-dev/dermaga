<script lang="ts">
	import { LogOut, Menu, Moon, Plus, Search, Sun } from '@lucide/svelte'
	import * as Sheet from '#lib/components/ui/sheet/index.js'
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

	const inBar = (href: string) => NAV.find((item) => item.href === href)!
	const BAR = [
		inBar('/'),
		inBar('/projects'),
		{
			href: '/apps/new',
			label: 'Add',
			icon: Plus,
			active: (path: string) => path === '/apps/new'
		},
		inBar('/server')
	]
	const MORE = NAV.filter((item) => !BAR.some((b) => b.href === item.href))

	// The wizard lives under /apps, which is also Projects: only "Add" is current there.
	let current = $derived(
		(
			BAR.find((i) => i.href === '/apps/new' && i.active(pathname)) ??
			BAR.find((i) => i.active(pathname))
		)?.href
	)

	const ITEM =
		'flex h-20 flex-1 flex-col items-center gap-0.75 pt-2.5 text-xs font-semibold focus-visible:-outline-offset-3'
	const ROW =
		'flex min-h-12.5 w-full items-center gap-3 rounded-sm px-3 text-left font-medium hover:bg-hover'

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
		<a
			href={item.href}
			aria-current={current === item.href ? 'page' : undefined}
			class={[
				ITEM,
				current === item.href ? 'text-accent-text' : 'text-muted-foreground'
			]}
		>
			<item.icon class="size-6" />
			{item.label}
		</a>
	{/each}
	<button
		type="button"
		onclick={() => (moreOpen = true)}
		aria-haspopup="dialog"
		class={[ITEM, !current ? 'text-accent-text' : 'text-muted-foreground']}
	>
		<Menu class="size-6" />
		More
	</button>
</nav>

<Sheet.Root bind:open={moreOpen}>
	<Sheet.Content
		side="bottom"
		class="max-h-[88dvh] gap-2 overflow-y-auto p-5 pb-[calc(20px+env(safe-area-inset-bottom))]"
	>
		<Sheet.Title class="text-[23px] font-bold tracking-[-0.015em]">
			More
		</Sheet.Title>
		<nav aria-label="More pages" class="flex flex-col">
			{#each MORE as item (item.href)}
				<a
					href={item.href}
					onclick={() => (moreOpen = false)}
					aria-current={item.active(pathname) ? 'page' : undefined}
					class={[ROW, item.active(pathname) && 'text-accent-text']}
				>
					<item.icon class="size-5.25" />
					{item.label}
				</a>
			{/each}
			<button type="button" class={ROW} onclick={() => choose(onOpenSearch)}>
				<Search class="size-5.25" />
				Search
			</button>
			<button type="button" class={ROW} onclick={onToggleTheme}>
				{#if isDark}<Sun class="size-5.25" />{:else}<Moon
						class="size-5.25"
					/>{/if}
				{isDark ? 'Switch to light mode' : 'Switch to dark mode'}
			</button>
			<button type="button" class={ROW} onclick={() => choose(onLogout)}>
				<LogOut class="size-5.25" />
				Sign out
			</button>
		</nav>
	</Sheet.Content>
</Sheet.Root>
