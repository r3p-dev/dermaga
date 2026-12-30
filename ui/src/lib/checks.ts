import type { IconName } from '#lib/icons.js'
import type { DoctorCheckResult } from '#lib/types/api.js'

export interface CheckNews {
	name: string
	title: string
	text: string
	icon: IconName
	action?: [label: string, href: string]
}

interface Words {
	fine: string
	bad: string
	icon: IconName
	text?: string
	action?: [label: string, href: string]
}

// What each check of `dermaga doctor` means for the owner. A name that is not here shows as it is.
const WORDS: Record<string, Words> = {
	sockets: {
		fine: 'Websites are reachable',
		bad: 'Visitors cannot reach your websites',
		icon: 'globe'
	},
	traefik: {
		fine: 'The web entrance works',
		bad: 'The web entrance does not work',
		icon: 'globe'
	},
	'traefik owner': {
		fine: 'dermaga manages the web entrance',
		bad: 'Another tool manages the web entrance',
		icon: 'globe'
	},
	'traefik file provider': {
		fine: 'The web entrance knows every address',
		bad: 'The web entrance refused some addresses',
		icon: 'globe'
	},
	'traefik image': {
		fine: 'The web entrance is up to date',
		bad: 'The web entrance is not up to date',
		icon: 'globe'
	},
	firewall: {
		fine: 'The firewall is on',
		bad: 'The firewall is off',
		icon: 'lock'
	},
	fail2ban: {
		fine: 'Attackers get blocked',
		bad: 'Attackers do not get blocked',
		icon: 'lock'
	},
	'security updates': {
		fine: 'Security updates install by themselves',
		bad: 'Security updates do not install by themselves',
		icon: 'download'
	},
	clock: {
		fine: 'The clock is right',
		bad: 'The clock is wrong',
		icon: 'clock'
	},
	lingering: {
		fine: 'Apps start by themselves after a restart',
		bad: 'Apps do not start by themselves after a restart',
		icon: 'back'
	},
	'network-online': {
		fine: 'The network is ready soon after a restart',
		bad: 'The network was slow after the last restart',
		icon: 'clock'
	},
	restart: {
		fine: 'No restart is needed',
		bad: 'The server needs a restart',
		icon: 'back',
		text: 'A system update waits for it. The server restarts by itself at 04:00.'
	},
	'project networks': {
		fine: 'Databases and private apps are closed to other projects',
		bad: 'Some projects can still reach each other',
		icon: 'lock',
		action: ['Open projects', '/projects']
	},
	'database backups': {
		fine: 'Backups work',
		bad: 'A backup is late or missing',
		icon: 'database',
		action: ['Open databases', '/projects']
	},
	disk: {
		fine: 'There is enough space',
		bad: 'The server is almost full',
		icon: 'server'
	},
	memory: {
		fine: 'There is enough memory',
		bad: 'The memory is almost full',
		icon: 'server'
	},
	totp: {
		fine: 'Sign-in asks for a code from your phone',
		bad: 'No code from your phone at sign-in',
		icon: 'phone',
		text: 'Anyone can open the sign-in page. A second step keeps them out.',
		action: ['Set up', '/two-factor']
	},
	github: {
		fine: 'GitHub answers',
		bad: 'The connection to GitHub does not work',
		icon: 'github',
		action: ['Open GitHub', '/settings/github']
	},
	certificates: {
		fine: 'Secure connections renew by themselves',
		bad: 'A secure connection does not renew',
		icon: 'lock',
		action: ['Open domains', '/domains']
	},
	'domains dns': {
		fine: 'Every address points here',
		bad: 'An address does not point here',
		icon: 'globe',
		action: ['Fix address', '/domains']
	},
	podman: {
		fine: 'Podman is new enough',
		bad: 'Podman is too old',
		icon: 'box'
	},
	subuids: {
		fine: 'Apps have their own user numbers',
		bad: 'Apps have no user numbers of their own',
		icon: 'user'
	},
	subgids: {
		fine: 'Apps have their own group numbers',
		bad: 'Apps have no group numbers of their own',
		icon: 'user'
	},
	capabilities: {
		fine: 'No app has more rights than allowed',
		bad: 'An app has more rights than allowed',
		icon: 'alert'
	},
	'acme ca': {
		fine: 'Certificates come from Let’s Encrypt',
		bad: 'Certificates come from a test service',
		icon: 'lock'
	},
	'dns resolver': {
		fine: 'Addresses are looked up as usual',
		bad: 'Addresses are looked up with a test service',
		icon: 'globe'
	},
	'release source': {
		fine: 'Updates come from the dermaga website',
		bad: 'Updates come from a test service',
		icon: 'download'
	},
	'image cleanup': {
		fine: 'Old versions are removed',
		bad: 'Old versions could not be removed',
		icon: 'server'
	}
}

const sentence = (s: string) => {
	const text = s.trim()
	if (!text) return ''
	return (
		text[0].toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? '' : '.')
	)
}

export function problemsOf(checks: DoctorCheckResult[]): CheckNews[] {
	return checks
		.filter((c) => c.status !== 'ok')
		.sort((a, b) => Number(b.status === 'fail') - Number(a.status === 'fail'))
		.flatMap((c): CheckNews[] => {
			const words = WORDS[c.name]
			const icon = words?.icon ?? 'alert'
			const action = words?.action
			const text =
				words?.text ?? [c.detail, c.fix].map((s) => sentence(s ?? '')).join(' ')
			// "DNS does not point to 203.0.113.24: a.example.com, b.example.com"
			const wrong = /^DNS does not point to (\S+): (.+)$/.exec(c.detail)
			if (c.name === 'domains dns' && wrong)
				return wrong[2].split(', ').map((host) => ({
					name: `${c.name} ${host}`,
					title: `${host} does not point here`,
					text: `Point it to ${wrong[1]} where you bought the name.`,
					icon,
					action
				}))
			return [
				{
					name: c.name,
					title: words?.bad ?? sentence(c.name),
					text: text.trim(),
					icon,
					action
				}
			]
		})
}

export const fineOnes = (checks: DoctorCheckResult[]): string[] =>
	checks
		.filter((c) => c.status === 'ok')
		.map((c) => WORDS[c.name]?.fine ?? sentence(c.name).replace(/\.$/, ''))

const many = (n: number, one: string, more: string) => (n === 1 ? one : more)

export function serverTitle(checks: DoctorCheckResult[]): string {
	const bad = problemsOf(checks).length
	if (checks.some((c) => c.status === 'fail'))
		return bad === 1
			? 'Your server needs you'
			: `${bad} things on your server need you`
	return 'Your server is healthy'
}

export function serverText(
	uptimeSec: number,
	checks: DoctorCheckResult[]
): string {
	const days = Math.floor(uptimeSec / 86_400)
	const hours = Math.floor(uptimeSec / 3600)
	const on =
		days > 0
			? `${days} ${many(days, 'day', 'days')}`
			: hours > 0
				? `${hours} ${many(hours, 'hour', 'hours')}`
				: 'less than an hour'
	const fine = fineOnes(checks).length
	const bad = problemsOf(checks).length
	const news =
		bad === 0
			? fine === 1
				? 'The only check is fine.'
				: `All ${fine} checks are fine.`
			: `${fine} ${many(fine, 'check is', 'checks are')} fine, ${bad} ${many(bad, 'needs', 'need')} a look.`
	return `It has been on for ${on}. ${news}`
}
