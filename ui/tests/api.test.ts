import { afterEach, describe, expect, test } from 'bun:test'
import {
	checkDomainDNS,
	checkPanelDomainDNS,
	completeGitHubCallback,
	createApp,
	disconnectGitHub,
	getSession,
	login,
	logout,
	syncGitHub
} from '../src/lib/api.js'

const realFetch = globalThis.fetch

afterEach(() => {
	globalThis.fetch = realFetch
})

describe('api non-JSON error handling', () => {
	test('login handles plain text 429 from Traefik rate limit without JSON.parse error', async () => {
		globalThis.fetch = (async () =>
			new Response('Too Many Requests\n', {
				status: 429,
				statusText: 'Too Many Requests',
				headers: { 'Content-Type': 'text/plain; charset=utf-8' }
			})) as unknown as typeof fetch

		const res = await login({ password: 'secret' })
		expect(res.success).toBe(false)
		expect(res.error).toContain('Too Many Requests')
		expect(res.error).not.toContain('JSON.parse')
	})

	test('login handles HTML 502 error body cleanly', async () => {
		globalThis.fetch = (async () =>
			new Response('<html><body>Bad Gateway</body></html>', {
				status: 502,
				statusText: 'Bad Gateway',
				headers: { 'Content-Type': 'text/html' }
			})) as unknown as typeof fetch

		const res = await login({ password: 'secret' })
		expect(res.success).toBe(false)
		expect(res.error).toBeTruthy()
		expect(res.error).not.toContain('JSON.parse')
	})

	test('other mutating helpers handle non-JSON error replies', async () => {
		globalThis.fetch = (async () =>
			new Response('Bad Gateway', {
				status: 502,
				statusText: 'Bad Gateway',
				headers: { 'Content-Type': 'text/plain' }
			})) as unknown as typeof fetch

		expect((await logout()).success).toBe(false)
		expect((await checkDomainDNS({ domain: 'a.example.com' })).error).toContain(
			'Bad Gateway'
		)
		expect(
			(await checkPanelDomainDNS({ domain: 'p.example.com' })).error
		).toContain('Bad Gateway')
		expect(
			(await completeGitHubCallback({ code: 'x', state: 'y' })).error
		).toContain('Bad Gateway')
		expect((await syncGitHub()).error).toContain('Bad Gateway')
		expect((await disconnectGitHub({})).error).toContain('Bad Gateway')
	})

	test('createApp includes server field validation reasons when error is validation failed', async () => {
		globalThis.fetch = (async () =>
			new Response(
				JSON.stringify({
					error: 'validation failed',
					fields: { domain: 'primary domain is required' }
				}),
				{
					status: 400,
					headers: { 'Content-Type': 'application/json' }
				}
			)) as unknown as typeof fetch

		const res = await createApp({
			name: 'my-app',
			source_type: 'image',
			image_ref: 'nginx:1.27',
			port: 80,
			health_type: 'http',
			health_path: '/',
			domain: ''
		})
		expect(res.ok).toBe(false)
		expect(res.error).toContain('primary domain is required')
	})

	test('getSession throws clean error on non-JSON 503', async () => {
		globalThis.fetch = (async () =>
			new Response('Service Unavailable', {
				status: 503,
				statusText: 'Service Unavailable',
				headers: { 'Content-Type': 'text/plain' }
			})) as unknown as typeof fetch

		await expect(getSession()).rejects.toThrow('Service Unavailable')
	})
})
