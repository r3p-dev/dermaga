import { execFileSync } from 'node:child_process'
import { createServer as createProxy, request } from 'node:http'
import { createSocket } from 'node:dgram'
import { createServer } from 'node:https'
import { deflateSync, crc32 } from 'node:zlib'
import {
	connect,
	createServer as createPlain,
	type AddressInfo,
	type Server,
	type Socket
} from 'node:net'
import { TLSSocket } from 'node:tls'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

const hash = (c: string) => 'sha256:' + c.repeat(64)
const arch = { x64: 'amd64', arm64: 'arm64' }[process.arch as 'x64' | 'arm64']

// Every address outside this machine ends here, so the daemon's own registry client is tested and
// nothing leaves the machine. It is a registry with every image, except one called "nothing", and GitHub
// with one repository, acme/storefront.
const repository = {
	id: 10,
	name: 'storefront',
	full_name: 'acme/storefront',
	owner: { login: 'acme' },
	private: false,
	default_branch: 'main',
	html_url: 'https://github.com/acme/storefront'
}
const file = (text: string) => ({
	type: 'file',
	size: text.length,
	encoding: 'base64',
	content: Buffer.from(text).toString('base64')
})

function github(path: string, appKey: string): unknown {
	if (path.startsWith('/app-manifests/'))
		return {
			id: 1,
			slug: 'dermaga-e2e',
			name: 'dermaga-e2e',
			html_url: 'https://github.com/apps/dermaga-e2e',
			pem: appKey,
			client_id: 'id',
			client_secret: 'made-up'
		}
	if (path.endsWith('/access_tokens'))
		return {
			token: 'made-up',
			expires_at: new Date(Date.now() + 3_600_000).toISOString()
		}
	if (path.startsWith('/app/installations'))
		return [
			{
				id: 42,
				account: { login: 'acme', type: 'Organization' },
				repository_selection: 'selected',
				html_url: ''
			}
		]
	if (path.startsWith('/installation/repositories'))
		return {
			total_count: 1,
			repositories: [
				{
					...repository,
					pushed_at: new Date(Date.now() - 125_000).toISOString()
				}
			]
		}
	if (path.includes('/git/trees/'))
		return {
			tree: ['Containerfile', '.env.example'].map((path) => ({
				path,
				type: 'blob'
			}))
		}
	if (path.includes('/contents/Containerfile'))
		return file('FROM scratch\nEXPOSE 8080\n')
	if (path.includes('/contents/.env.example')) return file('API_TOKEN=\n')
	if (path.includes('/branches?')) return [{ name: 'main' }]
	return {}
}

// Connects GitHub the way the browser does it, on the panel's public socket.
export async function connectGitHub(socketPath: string, password: string) {
	let cookie = ''
	const post = (path: string, body: unknown) =>
		new Promise<string>((resolve, reject) => {
			const req = request(
				{
					socketPath,
					path,
					method: 'POST',
					headers: {
						Host: 'panel.example.test',
						Origin: 'https://panel.example.test',
						'Content-Type': 'application/json',
						Cookie: cookie
					}
				},
				(res) => {
					cookie ||= (res.headers['set-cookie']?.[0] ?? '').split(';')[0]
					let text = ''
					res.on('data', (part) => (text += part))
					res.on('end', () =>
						res.statusCode === 200
							? resolve(text)
							: reject(new Error(`${path}: ${res.statusCode} ${text}`))
					)
				}
			)
			req.on('error', reject)
			req.end(JSON.stringify(body))
		})
	await post('/api/auth/login', { password })
	const { action_url } = JSON.parse(
		await post('/api/settings/github/manifest', {})
	)
	const state = new URL(action_url).searchParams.get('state')
	await post('/api/settings/github/callback', { code: 'code', state })
	await post('/api/settings/github/sync', {})
}

// A red picture of 1200 by 630, as a website has for sharing.
function sharePicture(): Buffer {
	const chunk = (type: string, data: Buffer) => {
		const body = Buffer.concat([Buffer.from(type), data])
		const out = Buffer.alloc(body.length + 8)
		out.writeUInt32BE(data.length)
		body.copy(out, 4)
		out.writeUInt32BE(crc32(body), body.length + 4)
		return out
	}
	const head = Buffer.alloc(13)
	head.writeUInt32BE(1200, 0)
	head.writeUInt32BE(630, 4)
	head.set([8, 2], 8) // 8 bits, red green blue
	const row = Buffer.alloc(1 + 1200 * 3)
	for (let x = 0; x < 1200; x++) row[1 + x * 3] = 220
	return Buffer.concat([
		Buffer.from('\x89PNG\r\n\x1a\n', 'latin1'),
		chunk('IHDR', head),
		chunk('IDAT', deflateSync(Buffer.concat(Array(630).fill(row)))),
		chunk('IEND', Buffer.alloc(0))
	])
}

// Says that every name that starts with "pic-" points to this server; there are no other names.
async function nameServer() {
	const dns = createSocket('udp4')
	dns.on('message', (ask, from) => {
		const end = ask.indexOf(0, 12) + 5
		const known = ask.toString('latin1', 13, 17) === 'pic-'
		const answer = known && ask[end - 3] === 1
		dns.send(
			Buffer.concat([
				ask.subarray(0, 2),
				Buffer.from([0x81, known ? 0x80 : 0x83, 0, 1, 0, answer ? 1 : 0]),
				Buffer.alloc(4),
				ask.subarray(12, end),
				Buffer.from(
					answer
						? [0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 9, 0, 4, 203, 0, 113, 10]
						: []
				)
			]),
			from.port,
			from.address
		)
	})
	await new Promise<void>((done) => dns.bind(0, '127.0.0.1', done))
	return dns
}

export interface Mail {
	port: number
	letters: { login: string; to: string; text: string }[]
}

// Enough SMTP for one letter: it asks for encryption first, then for a login.
function mailServer(key: Buffer, cert: Buffer, letters: Mail['letters']) {
	const talk = (socket: Socket, safe: boolean) => {
		let rest = ''
		let login = ''
		let to = ''
		let body: string[] | null = null
		const say = (line: string) => socket.write(line + '\r\n')
		const onData = (part: Buffer) => {
			rest += part
			for (let end; (end = rest.indexOf('\r\n')) >= 0;) {
				const line = rest.slice(0, end)
				rest = rest.slice(end + 2)
				if (body) {
					if (line !== '.') {
						body.push(line)
						continue
					}
					letters.push({ login, to, text: body.join('\n') })
					body = null
					say('250 ok')
				} else if (line.startsWith('EHLO'))
					say(`250-localhost\r\n250 ${safe ? 'AUTH PLAIN' : 'STARTTLS'}`)
				else if (line === 'STARTTLS') {
					socket.off('data', onData)
					say('220 go')
					talk(new TLSSocket(socket, { isServer: true, key, cert }), true)
					return
				} else if (line.startsWith('AUTH PLAIN ')) {
					login = Buffer.from(line.slice(11), 'base64')
						.toString()
						.replaceAll('\0', ' ')
						.trim()
					say('235 ok')
				} else if (line.startsWith('RCPT TO:')) {
					to = line.slice(8)
					say('250 ok')
				} else if (line === 'DATA') {
					body = []
					say('354 go')
				} else if (line === 'QUIT') socket.end('221 bye\r\n')
				else say('250 ok')
			}
		}
		socket.on('data', onData)
		socket.on('error', () => socket.destroy())
	}
	return createPlain((socket) => {
		socket.write('220 localhost\r\n')
		talk(socket, false)
	})
}

export async function startOutside(dir: string, mail: Mail) {
	const key = join(dir, 'outside.key')
	const cert = join(dir, 'outside.crt')
	execFileSync(
		'openssl',
		[
			...'req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1'.split(
				' '
			),
			...['-subj', '/CN=dermaga e2e', '-keyout', key, '-out', cert],
			...[
				'-addext',
				'subjectAltName=DNS:registry-1.docker.io,DNS:registry.example.test,DNS:api.github.com,DNS:localhost'
			]
		],
		{ stdio: 'ignore' }
	)
	const appKey = execFileSync('openssl', ['genrsa', '-traditional', '2048'], {
		encoding: 'utf8',
		stdio: ['ignore', 'pipe', 'ignore']
	})
	const outside = createServer(
		{ key: readFileSync(key), cert: readFileSync(cert) },
		(req, res) => {
			const path = decodeURIComponent(req.url ?? '')
			if (path.includes('nothing')) {
				res.writeHead(404).end()
				return
			}
			// The websites of this server, as Traefik would answer for them.
			if (req.headers.host?.startsWith('pic-')) {
				if (path === '/share.png') res.end(sharePicture())
				else
					res.end(
						req.headers.host.startsWith('pic-none')
							? '<h1>No picture</h1>'
							: '<meta property="og:image" content="/share.png">'
					)
				return
			}
			if (req.headers.host === 'api.github.com') {
				res.writeHead(200, { 'Content-Type': 'application/json' })
				res.end(JSON.stringify(github(path, appKey)))
				return
			}
			const body = path.includes('/blobs/')
				? {
						os: 'linux',
						architecture: arch,
						config: {
							ExposedPorts: { '7700/tcp': {} },
							Env: ['PG_MAJOR=18', 'PGDATA=/var/lib/postgresql/18/docker']
						}
					}
				: {
						schemaVersion: 2,
						mediaType: 'application/vnd.oci.image.manifest.v1+json',
						config: { digest: hash('c') }
					}
			res.writeHead(200, {
				'Content-Type': 'application/vnd.oci.image.manifest.v1+json',
				'Docker-Content-Digest': /sha256:\w{64}$/.exec(path)?.[0] ?? hash('a')
			})
			res.end(req.method === 'HEAD' ? undefined : JSON.stringify(body))
		}
	)
	const proxy = createProxy((_, res) => res.writeHead(502).end())
	proxy.on('connect', (_, client) => {
		const server = connect((outside.address() as AddressInfo).port, '127.0.0.1')
		client.write('HTTP/1.1 200 OK\r\n\r\n')
		client.pipe(server).pipe(client)
		client.on('error', () => server.destroy())
		server.on('error', () => client.destroy())
	})
	const listen = (s: Server) =>
		new Promise<void>((done) => s.listen(0, '127.0.0.1', done))
	await listen(outside)
	await listen(proxy)
	const post = mailServer(readFileSync(key), readFileSync(cert), mail.letters)
	await listen(post)
	mail.port = (post.address() as AddressInfo).port
	const dns = await nameServer()
	const url = `http://127.0.0.1:${(proxy.address() as AddressInfo).port}`
	return {
		env: {
			HTTPS_PROXY: url,
			HTTP_PROXY: url,
			SSL_CERT_FILE: cert,
			DERMAGA_TRAEFIK_HTTPS: `127.0.0.1:${(outside.address() as AddressInfo).port}`,
			DERMAGA_DNS_RESOLVER: `127.0.0.1:${dns.address().port}`
		},
		stop() {
			outside.closeAllConnections()
			outside.close()
			proxy.close()
			post.close()
			dns.close()
		}
	}
}
