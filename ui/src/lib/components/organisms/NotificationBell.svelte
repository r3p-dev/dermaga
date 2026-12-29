<script lang="ts">
	import { goto } from '$app/navigation'
	import { Popover } from 'bits-ui'
	import { Bell } from '@lucide/svelte'
	import { buttonVariants } from '#lib/components/ui/button/index.js'
	import {
		bell,
		loadNotifications,
		markRead
	} from '#lib/notifications.svelte.js'
	import { timeAgo } from '#lib/time.js'
	import type { NotificationItem } from '#lib/types/api.js'

	let {
		side = 'bottom',
		align = 'start'
	}: {
		side?: 'bottom' | 'right'
		align?: 'start' | 'end'
	} = $props()

	let open = $state(false)

	const DOT: Record<string, string> = {
		error: 'bg-err',
		warning: 'bg-warn',
		info: 'bg-ok'
	}
	const ROW =
		'flex w-full items-start gap-2.5 rounded-sm p-3 text-left text-sm font-medium'

	function openItem(e: MouseEvent, item: NotificationItem) {
		// A new tab or window keeps the browser's own behaviour.
		if (!item.href || e.metaKey || e.ctrlKey || e.shiftKey) return
		e.preventDefault()
		open = false
		if (!item.read) markRead([item.id])
		goto(item.href)
	}
</script>

{#snippet row(item: NotificationItem)}
	<span
		aria-hidden="true"
		class="mt-1.75 size-2.5 shrink-0 rounded-full {item.resolved_at
			? 'bg-ok'
			: (DOT[item.severity] ?? 'bg-ok')}"
	></span>
	<span class="min-w-0 flex-1">
		<span
			class="block wrap-anywhere {item.read ? 'font-medium' : 'font-semibold'}"
		>
			{item.title}
			{#if !item.read}<span class="sr-only">(new)</span>{/if}
		</span>
		<span class="block font-normal wrap-anywhere text-muted-foreground">
			{#if item.resolved_at}
				Solved. {timeAgo(item.resolved_at)}
			{:else}
				{item.detail ? `${item.detail} ` : ''}{timeAgo(item.created_at)}
			{/if}
		</span>
	</span>
{/snippet}

<Popover.Root bind:open onOpenChange={(next) => next && loadNotifications()}>
	<Popover.Trigger
		class={[buttonVariants({ variant: 'ghost', size: 'icon' }), 'relative']}
		aria-label={bell.unread > 0
			? `Notifications, ${bell.unread} new`
			: 'Notifications'}
	>
		<Bell class="size-5.25" />
		{#if bell.unread > 0}
			<span
				aria-hidden="true"
				class="absolute top-1.75 right-1.75 size-3.25 rounded-full border-2 border-background bg-err"
			></span>
		{/if}
	</Popover.Trigger>
	<Popover.Portal>
		<Popover.Content
			{side}
			{align}
			sideOffset={6}
			collisionPadding={12}
			aria-label="Notifications"
			class="z-50 flex max-h-[min(36rem,80dvh)] w-[min(340px,calc(100vw-24px))] flex-col rounded-[16px] border border-border bg-popover p-1.5 text-popover-foreground shadow-(--shadow-pop) outline-none"
		>
			<div class="flex min-h-11 items-center justify-between gap-2 pl-3">
				<h2 class="font-bold">Notifications</h2>
				{#if bell.unread > 0}
					<button
						type="button"
						onclick={() => markRead()}
						class={buttonVariants({ variant: 'link', size: 'sm' })}
					>
						Mark all as read
					</button>
				{/if}
			</div>

			{#if bell.offline}
				<div role="status" class="rounded-sm bg-warn-bg p-3 text-sm text-warn">
					<b class="block font-semibold">No connection to the server.</b>
					{bell.loaded
						? 'This list may be old. Your websites may still work.'
						: 'Your websites may still work.'}
					<button
						type="button"
						onclick={() => loadNotifications()}
						class="block min-h-11 font-semibold underline"
					>
						Try again
					</button>
				</div>
			{:else if !bell.loaded}
				<p role="status" class="p-3 text-sm text-muted-foreground">Loading…</p>
			{/if}

			{#if bell.loaded}
				<ul class="overflow-y-auto p-0.75">
					{#each bell.items as item (item.id)}
						<li>
							{#if item.href}
								<a
									href={item.href}
									onclick={(e) => openItem(e, item)}
									class="{ROW} hover:bg-hover"
								>
									{@render row(item)}
								</a>
							{:else if !item.read}
								<button
									type="button"
									onclick={() => markRead([item.id])}
									title="Mark as read"
									class="{ROW} hover:bg-hover"
								>
									{@render row(item)}
								</button>
							{:else}
								<div class={ROW}>{@render row(item)}</div>
							{/if}
						</li>
					{:else}
						{#if !bell.offline}
							<li class="p-3 text-sm text-muted-foreground">
								Nothing yet. dermaga tells you here when something needs you.
							</li>
						{/if}
					{/each}
				</ul>
			{/if}

			<a
				href="/activity"
				onclick={() => (open = false)}
				class="flex min-h-11 items-center rounded-sm px-3 text-sm font-semibold text-accent-text hover:bg-hover"
			>
				See all activity
			</a>
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
