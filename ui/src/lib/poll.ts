// One run at a time. A call during a run waits for one more run after it, so it sees the newest data.
export function oneAtATime(run: () => Promise<void>): () => Promise<void> {
	let now: Promise<void> | null = null
	let next: Promise<void> | null = null
	const start = () => (now = run().finally(() => (now = null)))
	return () => {
		if (!now) return start()
		const again = () => {
			next = null
			return start()
		}
		return (next ??= now.then(again, again))
	}
}

// Calls load `ms` after the last one ended, only while the tab is visible. Returns how to stop it.
export function pollVisible(
	load: () => Promise<unknown>,
	ms: number
): () => void {
	let stopped = false
	const wait = () => setTimeout(tick, ms)
	let timer = wait()
	async function tick() {
		try {
			if (document.visibilityState === 'visible') await load()
		} finally {
			if (!stopped) timer = wait()
		}
	}
	return () => {
		stopped = true
		clearTimeout(timer)
	}
}
