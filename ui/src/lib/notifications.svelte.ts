import { getNotifications, markNotificationsRead } from '#lib/api.js'
import type { NotificationItem } from '#lib/types/api.js'

export const bell = $state<{
	items: NotificationItem[]
	unread: number
	loaded: boolean
	offline: boolean
}>({ items: [], unread: 0, loaded: false, offline: false })

export async function loadNotifications(): Promise<void> {
	try {
		const feed = await getNotifications(8)
		bell.items = feed.items
		bell.unread = feed.unread_count
		bell.loaded = true
		bell.offline = false
	} catch {
		// What was loaded before stays on screen, with a line that says it may be old.
		bell.offline = true
	}
}

// Without ids, every notification is marked as read.
export async function markRead(ids?: string[]): Promise<void> {
	for (const item of bell.items) {
		if (!item.read && (!ids || ids.includes(item.id))) {
			item.read = true
			bell.unread = ids ? Math.max(0, bell.unread - 1) : 0
		}
	}
	try {
		await markNotificationsRead(ids ? { ids } : {})
	} catch {
		// The next load shows what the server really has.
	}
	await loadNotifications()
}

// Loads now, on window focus, and every 60 s while the tab is visible.
export function watchNotifications(): () => void {
	const refresh = () => {
		if (document.visibilityState === 'visible') loadNotifications()
	}
	refresh()
	const timer = setInterval(refresh, 60_000)
	window.addEventListener('focus', refresh)
	return () => {
		clearInterval(timer)
		window.removeEventListener('focus', refresh)
	}
}
