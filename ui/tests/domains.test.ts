import { expect, test } from 'bun:test'
import { addressBadge, addressNews, worstAddress } from '../src/lib/domains'

const soon = new Date(Date.now() + 9.5 * 86_400_000).toISOString()
const address = (
	domain: string,
	dns_verified: boolean,
	status: string,
	more = {},
	live = true
) => ({
	domain,
	role: 'alias',
	live,
	dns_verified,
	certificate: { status, expiring_soon: false, ...more }
})
const works = address('works', true, 'active')
const ending = address('ending', true, 'active', {
	expiring_soon: true,
	expires_at: soon
})
const failed = address('failed', true, 'failed', {
	reason: 'No answer on port 80.',
	fix: 'Open it.'
})
const waiting = address('waiting', false, 'waiting_dns')
const moved = address('moved', false, 'active', { expires_at: soon })
const asked = address('asked', true, 'requesting')

test('only an address that points here with a good certificate works', () => {
	const label = (d: typeof works) => addressBadge(d).label
	expect([works, ending, failed, waiting, moved, asked].map(label)).toEqual([
		'Works',
		'Needs you',
		'Needs you',
		'Waiting',
		'Waiting',
		'Waiting'
	])
	expect(label(address('new', true, 'requesting', {}, false))).toBe(
		'From the first version'
	)
})

test('the news is about the address that visitors lose first', () => {
	expect(worstAddress([asked, waiting, failed, ending])).toBe(ending)
	expect(worstAddress([asked, waiting, failed])).toBe(failed)
	expect(worstAddress([asked, waiting])).toBe(waiting)
	expect(worstAddress([asked])).toBeUndefined()
})

test('the news follows the lookup, not a guess', () => {
	const ip = '203.0.113.24'
	expect(addressNews(ending, ip, false)).toEqual({
		title: 'ending does not point here.',
		text: 'Its secure connection ends in 9 days. Change its A record to 203.0.113.24.'
	})
	expect(addressNews(ending, ip, true).title).toBe(
		'ending did not get a new secure connection yet.'
	)
	expect(addressNews(ending, ip, null).title).not.toContain('point')
	expect(addressNews(waiting, ip, null).text).toBe(
		'Change its A record to 203.0.113.24.'
	)
	expect(addressNews(failed, ip, true).text).toBe(
		'No answer on port 80. Open it.'
	)
	expect(addressNews(waiting, ip, true).title).toBe('waiting points here now.')
})
