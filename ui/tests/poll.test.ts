import { afterEach, expect, test } from 'bun:test'
import { oneAtATime, pollVisible } from '../src/lib/poll.js'

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))
const tab = (visibilityState: string) =>
	((globalThis as { document?: unknown }).document = { visibilityState })
afterEach(() => {
	delete (globalThis as { document?: unknown }).document
})

test('never two runs at once, and calls during a run share one fresh run', async () => {
	let active = 0
	let most = 0
	let runs = 0
	const load = oneAtATime(async () => {
		runs++
		most = Math.max(most, ++active)
		await sleep(5)
		active--
	})
	await Promise.all([load(), load(), load()])
	expect({ most, runs }).toEqual({ most: 1, runs: 2 })
	await load()
	expect(runs).toBe(3)
})

test('a failed run does not block the next one', async () => {
	let runs = 0
	const load = oneAtATime(async () => {
		if (++runs === 1) throw new Error('offline')
	})
	const first = load()
	const second = load()
	await expect(first).rejects.toThrow('offline')
	await second
	expect(runs).toBe(2)
})

test('polls only a visible tab, waits for a slow answer, and stops', async () => {
	tab('hidden')
	let active = 0
	let most = 0
	let runs = 0
	const stop = pollVisible(async () => {
		runs++
		most = Math.max(most, ++active)
		await sleep(20)
		active--
	}, 2)
	await sleep(30)
	expect(runs).toBe(0)
	tab('visible')
	await sleep(80)
	expect(runs).toBeGreaterThan(1)
	expect(most).toBe(1)
	stop()
	await sleep(25)
	const after = runs
	await sleep(40)
	expect(runs).toBe(after)
})
