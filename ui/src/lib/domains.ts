import { timeAgo } from './time.js'
import type { GlobalDomainItem } from './types/api.js'

type Address = Pick<
	GlobalDomainItem,
	'domain' | 'role' | 'live' | 'dns_verified' | 'certificate'
>

export function addressBadge(d: Address): {
	label: string
	tone: 'ok' | 'warn' | 'err' | 'muted'
	pulse?: boolean
} {
	const { status, expiring_soon } = d.certificate
	if (!d.live) return { label: 'From the first version', tone: 'muted' }
	if (status === 'failed') return { label: 'Needs you', tone: 'err' }
	if (expiring_soon) return { label: 'Needs you', tone: 'warn' }
	if (d.dns_verified && status === 'active')
		return { label: 'Works', tone: 'ok' }
	return { label: 'Waiting', tone: 'warn', pulse: true }
}

// The address to speak about first: visitors lose one that works now before one that never worked.
export function worstAddress<T extends Address>(list: T[]): T | undefined {
	const rank = (d: T) =>
		d.certificate.expiring_soon
			? 0
			: d.certificate.status === 'failed'
				? 1
				: !d.dns_verified
					? 2
					: 3 // its first secure connection is on its way
	return list.toSorted((a, b) => rank(a) - rank(b)).find((d) => rank(d) < 3)
}

// pointsHere is what a lookup said just now; null when it could not be done.
export function addressNews(
	d: Address,
	ip: string,
	pointsHere: boolean | null
): { title: string; text: string } {
	const { status, expires_at, reason, fix } = d.certificate
	const ends = expires_at
		? `Its secure connection ends ${timeAgo(expires_at)}.`
		: ''
	if (pointsHere === false || (pointsHere === null && !d.dns_verified))
		return {
			title: `${d.domain} does not point here.`,
			text: `${ends} Change its A record to ${ip}.`.trim()
		}
	if (status === 'failed')
		return {
			title: `${d.domain} has no secure connection.`,
			text: [reason, fix].filter(Boolean).join(' ')
		}
	if (ends)
		return {
			title: `${d.domain} did not get a new secure connection yet.`,
			text: `${ends} dermaga keeps trying.`
		}
	return {
		title: `${d.domain} points here now.`,
		text: 'dermaga opens it after its next check.'
	}
}
