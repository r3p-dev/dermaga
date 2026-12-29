// "12 min ago", "3 h ago", "in 2 d" from an RFC 3339 timestamp returned by the API.
export function timeAgo(iso: string, now = Date.now()): string {
	const diff = Math.round((now - new Date(iso).getTime()) / 1000)
	if (Number.isNaN(diff)) return ''
	const s = Math.abs(diff)
	const say = (text: string) => (diff < 0 ? `in ${text}` : `${text} ago`)
	if (s < 60) return diff < 0 ? 'in seconds' : 'just now'
	if (s < 3600) return say(`${Math.floor(s / 60)} min`)
	if (s < 86400) return say(`${Math.floor(s / 3600)} h`)
	return say(`${Math.floor(s / 86400)} d`)
}

function clock(d: Date): string {
	return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

// "23 Dec 2026, 16:02"
export function fullDate(d: Date): string {
	const month = d.toLocaleString('en-GB', { month: 'short' })
	return `${d.getDate()} ${month} ${d.getFullYear()}, ${clock(d)}`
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
	return fullDate(d)
}
