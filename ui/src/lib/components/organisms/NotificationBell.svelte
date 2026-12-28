<script lang="ts">
	import { onMount } from 'svelte'
	import { AlertCircle, AlertTriangle, Bell, Info } from '@lucide/svelte'
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js'
	import { Button } from '#lib/components/ui/button/index.js'

	interface NotificationItemView {
		id: string
		event: string
		severity: 'error' | 'warning' | 'info'
		title: string
		detail: string
		href?: string
		read: boolean
		created_at: string
	}

	let open = $state(false)
	let loading = $state(false)
	let items = $state<NotificationItemView[]>([])
	let unreadCount = $state(0)
	let unavailable = $state(false)

	async function loadNotifications() {
		loading = true
		try {
			const res = await fetch('/api/notifications?limit=10&offset=0', {
				credentials: 'same-origin'
			})
			if (res.status === 404) {
				unavailable = true
				items = []
				unreadCount = 0
				return
			}
			if (!res.ok) return
			const data = (await res.json()) as {
				unread_count?: number
				items?: NotificationItemView[]
			}
			items = data.items ?? []
			unreadCount = data.unread_count ?? 0
		} catch {
			// Calm empty state when the notifications feed cannot be reached.
		} finally {
			loading = false
		}
	}

	async function markAllRead() {
		if (unavailable || unreadCount === 0) return
		try {
			const res = await fetch('/api/notifications/read', {
				method: 'POST',
				credentials: 'same-origin',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({})
			})
			if (res.ok) {
				items = items.map((n) => ({ ...n, read: true }))
				unreadCount = 0
			}
		} catch {
			// Ignore transient failures without disturbing the shell.
		}
	}

	onMount(() => {
		loadNotifications()
	})
</script>

<DropdownMenu.Root bind:open>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button
				{...props}
				variant="ghost"
				size="icon-sm"
				aria-label={unreadCount > 0
					? `Notifications (${unreadCount} unread)`
					: 'Notifications'}
				class="relative text-fg2 hover:bg-hover hover:text-foreground"
			>
				<Bell class="size-4" />
				{#if unreadCount > 0}
					<span
						aria-hidden="true"
						class="absolute top-1 right-1 size-2 rounded-full bg-err"
					></span>
				{/if}
			</Button>
		{/snippet}
	</DropdownMenu.Trigger>

	<DropdownMenu.Content
		align="end"
		class="w-80 rounded-xl p-0 shadow-(--shadow-pop)"
	>
		<div
			class="flex items-center justify-between border-b border-border px-3.5 py-2.5"
		>
			<span class="text-[13px] font-semibold text-foreground">
				Notifications
			</span>
			{#if unreadCount > 0}
				<button
					type="button"
					onclick={markAllRead}
					class="text-xs font-medium text-accent-text hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
				>
					Mark all read
				</button>
			{/if}
		</div>

		<div class="max-h-80 overflow-y-auto">
			{#if loading}
				<p class="px-3.5 py-6 text-center text-xs text-muted-foreground">
					Loading notifications…
				</p>
			{:else if items.length === 0}
				<p class="px-3.5 py-6 text-center text-xs text-muted-foreground">
					No notifications yet.
				</p>
			{:else}
				<div class="divide-y divide-border">
					{#each items as item (item.id)}
						<a
							href={item.href || '/activity'}
							onclick={() => (open = false)}
							class="flex items-start gap-2.5 px-3.5 py-2.5 transition-colors hover:bg-hover {item.read
								? 'opacity-75'
								: ''}"
						>
							<span
								class="mt-0.5 shrink-0 {item.severity === 'error'
									? 'text-err'
									: item.severity === 'warning'
										? 'text-warn'
										: 'text-accent-text'}"
							>
								{#if item.severity === 'error'}
									<AlertCircle class="size-4" />
								{:else if item.severity === 'warning'}
									<AlertTriangle class="size-4" />
								{:else}
									<Info class="size-4" />
								{/if}
							</span>
							<span class="min-w-0 flex-1">
								<span class="block text-[12.5px] font-medium text-foreground">
									{item.title}
								</span>
								<span class="block truncate text-xs text-muted-foreground">
									{item.detail}
								</span>
							</span>
							{#if !item.read}
								<span
									aria-label="Unread"
									class="mt-1.5 size-1.5 shrink-0 rounded-full bg-primary"
								></span>
							{/if}
						</a>
					{/each}
				</div>
			{/if}
		</div>

		<div class="border-t border-border px-3.5 py-2">
			<a
				href="/activity"
				onclick={() => (open = false)}
				class="block text-center text-xs font-medium text-accent-text hover:underline"
			>
				All activity
			</a>
		</div>
	</DropdownMenu.Content>
</DropdownMenu.Root>
