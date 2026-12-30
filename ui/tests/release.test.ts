import { expect, test } from 'bun:test'
import { deviceOf, newThings, versionWords } from '../src/lib/release.ts'

test('newThings: one short line for each bullet, without the Upgrade part', () => {
	const notes = `## Added

- **Scheduled backups:** every day,
  or every hour
- Clearer \`messages\` in [the panel](https://example.com)

### Upgrade

- Traefik restarts once

### Fixed

- A button
  that was gone`
	expect(newThings(notes)).toEqual([
		'Scheduled backups',
		'Clearer messages in the panel',
		'A button that was gone'
	])
	expect(newThings('')).toEqual([])
})

test('versionWords', () => {
	expect(versionWords('v0.18.0')).toBe('0.18.0')
	expect(versionWords('dev')).toBe('dev')
})

test('deviceOf reads the usual browsers', () => {
	const linux = deviceOf(
		'Mozilla/5.0 (X11; Linux x86_64; rv:142.0) Gecko/20100101 Firefox/142.0'
	)
	expect(linux).toEqual({
		name: 'Linux computer',
		browser: 'Firefox',
		phone: false
	})
	const phone = deviceOf(
		'Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 Version/19.0 Mobile/15E148 Safari/604.1'
	)
	expect(phone).toEqual({ name: 'iPhone', browser: 'Safari', phone: true })
	const edge = deviceOf(
		'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/142.0 Safari/537.36 Edg/142.0'
	)
	expect(edge).toEqual({
		name: 'Windows computer',
		browser: 'Edge',
		phone: false
	})
	expect(deviceOf('').name).toBe('Unknown device')
})
