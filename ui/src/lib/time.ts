// "2 minutes ago", "5 hours ago", "yesterday", "in 2 days" from an RFC 3339 timestamp returned by the API.
export function timeAgo(iso: string, now = Date.now()): string {
	const diff = Math.round((now - new Date(iso).getTime()) / 1000)
	if (Number.isNaN(diff)) return ''
	const s = Math.abs(diff)
	if (s < 60) return diff < 0 ? 'in seconds' : 'just now'
	const [n, unit] =
		s < 3600
			? [Math.floor(s / 60), 'minute']
			: s < 86400
				? [Math.floor(s / 3600), 'hour']
				: s < 14 * 86400
					? [Math.floor(s / 86400), 'day']
					: s < 61 * 86400
						? [Math.floor(s / 604800), 'week']
						: [Math.floor(s / 2629800), 'month']
	if (unit === 'day' && n === 1 && diff > 0) return 'yesterday'
	const text = `${n} ${unit}${n === 1 ? '' : 's'}`
	return diff < 0 ? `in ${text}` : `${text} ago`
}

function clock(d: Date): string {
	return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

// "23 Dec 2026, 16:02"
export function fullDate(d: Date): string {
	const month = d.toLocaleString('en-GB', { month: 'short' })
	return `${d.getDate()} ${month} ${d.getFullYear()}, ${clock(d)}`
}

// The same as the start of a sentence: "Yesterday".
export function timeAgoCap(iso: string): string {
	const text = timeAgo(iso)
	return text.charAt(0).toUpperCase() + text.slice(1)
}

// "Today, 16:02", "Yesterday, 16:42", then the full date.
export function dayAndTime(iso: string, now = new Date()): string {
	const d = new Date(iso)
	if (Number.isNaN(d.getTime())) return ''
	const midnight = (x: Date) =>
		new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
	const days = Math.round((midnight(now) - midnight(d)) / 86_400_000)
	if (days === 0) return `Today, ${clock(d)}`
	if (days === 1) return `Yesterday, ${clock(d)}`
	if (days === -1) return `Tomorrow, ${clock(d)}`
	return fullDate(d)
}

// "12 Feb 2027"
export const dayOnly = (iso: string) => fullDate(new Date(iso)).split(',')[0]

// The clock on the wall of the server, as a date without a zone: a schedule runs in that time.
export const serverClock = (iso: string | number, zone: string): string =>
	new Date(iso).toLocaleString('sv-SE', { timeZone: zone }).replace(' ', 'T')
