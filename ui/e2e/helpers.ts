import type { Page, Response } from '@playwright/test'

// Theme toggles and state changes start colour transitions; axe measuring mid-transition reports
// contrast between two half-blended colours. Infinite animations (pulse) are not transitions.
export async function settleTransitions(page: Page): Promise<void> {
	await page.evaluate(() =>
		Promise.all(
			document
				.getAnimations()
				.filter((a) => a instanceof CSSTransition)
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
