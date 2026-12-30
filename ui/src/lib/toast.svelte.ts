export type ToastTone = 'info' | 'ok' | 'warn' | 'err'

export interface ToastItem {
	id: number
	message: string
	tone: ToastTone
}

let seq = 0
export const toastState = $state<{ items: ToastItem[] }>({ items: [] })

export function pushToast(
	message: string,
	tone: ToastTone = 'info',
	durationMs = 4000
): number {
	const id = ++seq
	toastState.items = [...toastState.items, { id, message, tone }]
	if (durationMs > 0) {
		setTimeout(() => dismissToast(id), durationMs)
	}
	return id
}

export function dismissToast(id: number): void {
	toastState.items = toastState.items.filter((t) => t.id !== id)
}
