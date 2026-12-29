import AxeBuilder from '@axe-core/playwright'
import { expect, type Page, type Response } from '@playwright/test'

export const PASSWORD = 'correct-password-123'

// Theme toggles and state changes start colour transitions; axe measuring mid-transition reports
// contrast between two half-blended colours. Infinite animations (pulse) are not transitions.
// Inside a closed <details> a transition stands still and never finishes; axe does not look there either.
export async function settleTransitions(page: Page): Promise<void> {
	await page.evaluate(() =>
		Promise.all(
			document
				.getAnimations()
				.filter(
					(a) =>
						a instanceof CSSTransition &&
						(a.effect as KeyframeEffect).target?.checkVisibility()
				)
				.map((a) =>
					a.finished.then(
						() => undefined,
						() => undefined // cancelled transition: nothing left to wait for
					)
				)
		)
	)
}

// Pages that load their data behind a skeleton: start waiting before the navigation, await after it.
// A cold daemon on a CI runner can take longer than the 5 s an assertion waits (CI run 49445867941).
export function waitForAPI(page: Page, path: string): Promise<Response> {
	return page.waitForResponse(
		(r) => new URL(r.url()).pathname === path && r.request().method() === 'GET',
		{ timeout: 30_000 }
	)
}

export async function signIn(page: Page) {
	await page.goto('/login')
	await page.getByLabel('Password').fill(PASSWORD)
	await page.getByRole('button', { name: 'Sign in' }).click()
	await expect(page).toHaveURL(/\/$/)
	await page.getByRole('heading', { level: 1 }).waitFor()
}

// From the page itself, so the request has the session cookie and the origin of the panel.
export async function api<T>(
	page: Page,
	method: string,
	path: string,
	body?: unknown
): Promise<T> {
	const { status, data } = await page.evaluate(
		async ({ method, path, body }) => {
			const res = await fetch(path, {
				method,
				headers: { 'Content-Type': 'application/json' },
				body: body === undefined ? undefined : JSON.stringify(body)
			})
			return { status: res.status, data: await res.json().catch(() => null) }
		},
		{ method, path, body }
	)
	expect(status, `${method} ${path}`).toBeLessThan(300)
	return data as T
}

export const SIZES = [
	[1440, 900],
	[1280, 800],
	[834, 1112],
	[390, 844],
	[360, 640]
] as const

export async function checkLayout(page: Page, where: string, phone: boolean) {
	const found = await page.evaluate((phone) => {
		const name = (el: Element) =>
			`${el.tagName.toLowerCase()} "${(el.getAttribute('aria-label') ?? el.textContent ?? '').trim().slice(0, 30)}"`
		const seen = (el: Element) => {
			const box = el.getBoundingClientRect()
			return (
				box.width > 1 &&
				box.height > 1 &&
				el.checkVisibility({ visibilityProperty: true })
			)
		}
		const small = [...document.body.querySelectorAll('*')]
			.filter(
				(el) =>
					[...el.childNodes].some(
						(n) => n.nodeType === Node.TEXT_NODE && n.textContent!.trim()
					) && seen(el)
			)
			.filter((el) => parseFloat(getComputedStyle(el).fontSize) < 14)
			.map(name)
		const targets = phone
			? [
					...document.body.querySelectorAll(
						'a[href], button, input, textarea, [role="button"], [role="switch"]'
					)
				]
					// A checkbox is pressed through its label, a row through the layer its link lays over it.
					.map((el) =>
						el.matches('input[type="checkbox"]')
							? (el.closest('label') ?? el)
							: (el.querySelector(':scope > span.absolute.-inset-1\\.5') ?? el)
					)
					.filter(seen)
					.filter((el) => {
						const box = el.getBoundingClientRect()
						// A switch is pressed through the larger layer it draws around itself.
						const around = getComputedStyle(el, '::after')
						const grown = around.position === 'absolute' ? around : null
						const size = (side: 'width' | 'height') =>
							Math.max(box[side], parseFloat(grown?.[side] ?? '') || 0)
						// Half a pixel of rounding.
						return size('height') < 43.5 || size('width') < 43.5
					})
					.map((el) => {
						const box = el.getBoundingClientRect()
						return `${name(el)} ${Math.round(box.width)}x${Math.round(box.height)}`
					})
			: []
		return {
			wide: [...document.body.querySelectorAll('*')]
				.filter(
					(el) =>
						el.getBoundingClientRect().right > window.innerWidth + 1 &&
						!el.closest('nav')
				)
				.map((el) => `${name(el)} .${el.getAttribute('class')?.slice(0, 60)}`)
				.slice(0, 5),
			sideways: document.documentElement.scrollWidth - window.innerWidth,
			small,
			targets
		}
	}, phone)
	expect
		.soft(found.sideways, `${where}: sideways scroll ${found.wide.join('; ')}`)
		.toBeLessThanOrEqual(0)
	expect.soft(found.small, `${where}: text under 14 px`).toEqual([])
	expect.soft(found.targets, `${where}: touch targets under 44 px`).toEqual([])
}

export async function checkAxe(page: Page, where: string) {
	for (const dark of [false, true]) {
		await page.evaluate(
			(d) => document.documentElement.classList.toggle('dark', d),
			dark
		)
		await settleTransitions(page)
		const { violations } = await new AxeBuilder({ page })
			.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
			.analyze()
		expect.soft(violations, `${where} ${dark ? 'dark' : 'light'}`).toEqual([])
	}
	await page.evaluate(() => document.documentElement.classList.remove('dark'))
}

// What a database that a test answers itself says besides its own data.
export const databaseDefaults = {
	cache_memory: '',
	max_connections: 0,
	local_port: 0,
	free_bytes: 20_000_000_000,
	username: 'dermaga',
	database_name: 'app',
	backup: { state: 'none', next_at: '', elsewhere: false }
}
