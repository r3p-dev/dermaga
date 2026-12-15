<script lang="ts">
	import { Bell, Menu } from '@lucide/svelte'
	import * as Breadcrumb from '#lib/components/ui/breadcrumb/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	export interface Crumb {
		label: string
		href?: string
	}

	let {
		crumbs = [{ label: 'Projects' }],
		onOpenMobileMenu
	}: {
		crumbs?: Crumb[]
		onOpenMobileMenu: () => void
	} = $props()
</script>

<header
	class="sticky top-0 z-30 flex h-[52px] shrink-0 items-center gap-3 border-b border-border bg-background px-4 md:px-7"
>
	<Button
		variant="ghost"
		size="icon-sm"
		onclick={onOpenMobileMenu}
		aria-label="Open navigation menu"
		class="md:hidden"
	>
		<Menu class="size-4" />
	</Button>

	<Breadcrumb.Root class="min-w-0 flex-1">
		<Breadcrumb.List class="flex-nowrap">
			{#each crumbs as crumb, idx (crumb.label + idx)}
				{#if idx > 0}
					<Breadcrumb.Separator />
				{/if}
				<Breadcrumb.Item class="truncate">
					{#if idx === crumbs.length - 1 || !crumb.href}
						<Breadcrumb.Page
							class="truncate text-[13px] font-medium text-foreground"
						>
							{crumb.label}
						</Breadcrumb.Page>
					{:else}
						<Breadcrumb.Link
							href={crumb.href}
							class="truncate text-[13px] text-muted-foreground hover:text-foreground"
						>
							{crumb.label}
						</Breadcrumb.Link>
					{/if}
				</Breadcrumb.Item>
			{/each}
		</Breadcrumb.List>
	</Breadcrumb.Root>

	<div class="ml-auto flex items-center gap-2">
		<Button
			variant="ghost"
			size="icon-sm"
			href="/activity"
			aria-label="Notifications and activity"
			class="text-fg2 hover:bg-hover hover:text-foreground"
		>
			<Bell class="size-4" />
		</Button>
	</div>
</header>
