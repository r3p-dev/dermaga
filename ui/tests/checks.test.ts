import { describe, expect, test } from 'bun:test'
import {
	fineOnes,
	problemsOf,
	serverText,
	serverTitle
} from '../src/lib/checks'

const ok = { name: 'firewall', status: 'ok', detail: 'on' }
const totp = { name: 'totp', status: 'warn', detail: 'disabled', fix: 'x' }
const dns = {
	name: 'domains dns',
	status: 'fail',
	detail: 'DNS does not point to 203.0.113.24: a.example.com, b.example.com'
}

describe('checks', () => {
	test('one row for each wrong address, failures first', () => {
		expect(problemsOf([ok, totp, dns]).map((p) => p.title)).toEqual([
			'a.example.com does not point here',
			'b.example.com does not point here',
			'No code from your phone at sign-in'
		])
	})
	test('an unknown check shows what the server said', () => {
		const [p] = problemsOf([
			{ name: 'new thing', status: 'warn', detail: 'odd', fix: 'Run: x' }
		])
		expect(p).toMatchObject({ title: 'New thing.', text: 'Odd. Run: x.' })
		expect(fineOnes([{ name: 'new thing', status: 'ok', detail: '' }])).toEqual(
			['New thing']
		)
	})
	test('the news counts what is listed', () => {
		expect(serverText(21 * 86_400 + 5, [ok, totp])).toBe(
			'It has been on for 21 days. 1 check is fine, 1 needs a look.'
		)
		expect(serverText(60, [ok])).toBe(
			'It has been on for less than an hour. The only check is fine.'
		)
		expect(serverTitle([ok, totp])).toBe('Your server is healthy')
		expect(serverTitle([ok, dns])).toBe('2 things on your server need you')
	})
})
