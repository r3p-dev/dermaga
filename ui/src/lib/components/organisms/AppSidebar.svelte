<script lang="ts">
	import { LogOut, Moon, Plus, Search, Sun, UserRound } from '@lucide/svelte'
	import { Button } from '#lib/components/ui/button/index.js'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import IconTip from '../molecules/IconTip.svelte'
	import NotificationBell from './NotificationBell.svelte'
	import { NAV } from '#lib/nav.js'

	let {
		pathname,
		rail = false,
		deployingCount = 0,
		isDark = false,
		onOpenSearch,
		onToggleTheme,
		onLogout
	}: {
		pathname: string
		rail?: boolean
		deployingCount?: number
		isDark: boolean
		onOpenSearch: () => void
		onToggleTheme: () => void
		onLogout: () => void
	} = $props()

	let themeLabel = $derived(
		isDark ? 'Switch to light mode' : 'Switch to dark mode'
	)
</script>

{#if rail}
	<aside
		aria-label="Sidebar"
		class="sticky top-0 flex h-dvh w-20 shrink-0 flex-col items-center gap-1.5 overflow-y-auto border-r border-sidebar-border bg-sidebar py-5"
	>
		<a href="/" class="mb-2 rounded-sm">
			<img src="/logo.svg" alt="dermaga" class="h-7.5 w-8.5 object-contain" />
		</a>
		<IconTip label="Search" side="right">
			{#snippet children({ props })}
				<Button
					{...props}
					variant="ghost"
					size="icon-lg"
					aria-label="Search"
					onclick={onOpenSearch}
				>
					<Search class="size-5.75" />
				</Button>
			{/snippet}
		</IconTip>
		<nav aria-label="Main" class="flex flex-col gap-1.5">
			{#each NAV as item (item.href)}
				{@const active = item.active(pathname)}
				{@const busy = item.href === '/deployments' && deployingCount > 0}
				<IconTip label={item.label} side="right">
					{#snippet children({ props })}
						<Button
							{...props}
							href={item.href}
							variant="ghost"
							size="icon-lg"
							aria-label={busy
								? `${item.label}, ${deployingCount} updating now`
								: item.label}
							aria-current={active ? 'page' : undefined}
							class={[
								'relative',
								active && 'bg-accent-soft text-accent-text hover:bg-accent-soft'
							]}
						>
							<item.icon class="size-5.75" />
							{#if busy}
								<span
									aria-hidden="true"
									class="absolute top-2 right-2 size-2.5 rounded-full bg-warn"
								></span>
							{/if}
						</Button>
					{/snippet}
				</IconTip>
			{/each}
		</nav>
		<div class="mt-auto flex flex-col items-center gap-1.5 pt-3">
			<NotificationBell side="right" align="end" />
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="icon" aria-label="Account">
							<UserRound class="size-5.25" />
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content side="right" align="end">
					<DropdownMenu.Label>admin</DropdownMenu.Label>
					<DropdownMenu.Item onclick={onToggleTheme}>
						{#if isDark}<Sun />{:else}<Moon />{/if}
						{themeLabel}
					</DropdownMenu.Item>
					<DropdownMenu.Item onclick={onLogout}>
						<LogOut />
						Sign out
					</DropdownMenu.Item>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			<IconTip label="Add app" side="right">
				{#snippet children({ props })}
					<Button
						{...props}
						href="/apps/new"
						size="icon-lg"
						aria-label="Add app"
					>
						<Plus class="size-5.5" />
					</Button>
				{/snippet}
			</IconTip>
		</div>
	</aside>
{:else}
	<aside
		aria-label="Sidebar"
		class="sticky top-0 flex h-dvh w-62 shrink-0 flex-col overflow-y-auto border-r border-sidebar-border bg-sidebar px-4 pt-5 pb-4"
	>
		<div class="flex items-center pb-4 pl-3">
			<a href="/" class="flex flex-1 items-center gap-3 rounded-sm">
				<img src="/logo.svg" alt="dermaga" class="h-7 w-8 object-contain" />
				<span
					class="text-[19px] font-bold tracking-[-0.01em]"
					aria-hidden="true"
				>
					dermaga
				</span>
			</a>
			<NotificationBell />
		</div>

		<button
			type="button"
			onclick={onOpenSearch}
			class="mb-3 flex h-11 shrink-0 items-center gap-3 rounded-md bg-secondary px-3.5 text-left text-sm font-medium text-muted-foreground hover:bg-muted-bg"
		>
			<Search class="size-4.75 shrink-0" />
			<span class="flex-1">Search</span>
			<kbd class="font-sans text-xs">⌘K</kbd>
		</button>

		<nav aria-label="Main" class="flex flex-col gap-1">
			{#each NAV as item (item.href)}
				{@const active = item.active(pathname)}
				<a
					href={item.href}
					aria-current={active ? 'page' : undefined}
					class={[
						'flex h-11 items-center gap-3 rounded-md px-3.5 text-sm',
						active
							? 'bg-accent-soft font-semibold text-accent-text'
							: 'font-medium text-fg2 hover:bg-hover'
					]}
				>
					<item.icon class="size-5 shrink-0" />
					<span class="flex-1">{item.label}</span>
					{#if item.href === '/deployments' && deployingCount > 0}
						<span
							title={`${deployingCount} updating now`}
							class="inline-flex h-6 min-w-6 items-center justify-center rounded-full bg-warn-bg px-1.5 text-xs font-semibold text-warn"
						>
							{deployingCount}
						</span>
					{/if}
				</a>
			{/each}
		</nav>

		<div class="mt-auto flex flex-col gap-3 pt-4">
			<Button href="/apps/new">
				<Plus />
				Add app
			</Button>
			<div class="flex items-center pl-3">
				<span class="flex-1 text-sm font-semibold">admin</span>
				<IconTip label={themeLabel}>
					{#snippet children({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							aria-label={themeLabel}
							onclick={onToggleTheme}
						>
							{#if isDark}<Sun class="size-5" />{:else}<Moon
									class="size-5"
								/>{/if}
						</Button>
					{/snippet}
				</IconTip>
				<IconTip label="Sign out">
					{#snippet children({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							aria-label="Sign out"
							onclick={onLogout}
						>
							<LogOut class="size-5" />
						</Button>
					{/snippet}
				</IconTip>
			</div>
		</div>
	</aside>
{/if}
