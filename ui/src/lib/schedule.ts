export const DAYS = [
	['Mon', 'Monday'],
	['Tue', 'Tuesday'],
	['Wed', 'Wednesday'],
	['Thu', 'Thursday'],
	['Fri', 'Friday'],
	['Sat', 'Saturday'],
	['Sun', 'Sunday']
] as const

export type Every = 'quarter' | 'hour' | 'day' | 'week' | 'manual' | 'own'
export interface Plan {
	every: Every
	day: string
	time: string
	/** A systemd calendar line that the choices cannot say. */
	own: string
}

// The five choices of the form, from and to a systemd calendar line (JOB-1).
export function readSchedule(schedule: string): Plan {
	const plan: Plan = { every: 'own', day: 'Mon', time: '02:00', own: '' }
	const s = schedule.trim()
	const m =
		/^(?:(Mon|Tue|Wed|Thu|Fri|Sat|Sun) )?\*-\*-\* (\d{2}:\d{2})(?::00)?$/.exec(
			s
		)
	if (s === 'manual') return { ...plan, every: 'manual' }
	if (s === '*:0/15') return { ...plan, every: 'quarter' }
	if (s === 'hourly') return { ...plan, every: 'hour' }
	if (s === 'daily') return { ...plan, every: 'day', time: '00:00' }
	if (s === 'weekly') return { ...plan, every: 'week', time: '00:00' }
	if (m)
		return m[1]
			? { ...plan, every: 'week', day: m[1], time: m[2] }
			: { ...plan, every: 'day', time: m[2] }
	return { ...plan, own: s }
}

export function writeSchedule(p: Plan): string {
	switch (p.every) {
		case 'manual':
			return 'manual'
		case 'quarter':
			return '*:0/15'
		case 'hour':
			return 'hourly'
		case 'day':
			return `*-*-* ${p.time}:00`
		case 'week':
			return `${p.day} *-*-* ${p.time}:00`
		default:
			return p.own.trim()
	}
}

export function scheduleWords(schedule: string): string {
	const p = readSchedule(schedule)
	switch (p.every) {
		case 'manual':
			return 'Only by hand'
		case 'quarter':
			return 'Every 15 minutes'
		case 'hour':
			return 'Every hour'
		case 'day':
			return `Every day at ${p.time}`
		case 'week':
			return `Every ${DAYS.find(([d]) => d === p.day)![1]} at ${p.time}`
		default:
			return p.own
	}
}

// When a daily or weekly time comes next, seen from `now` on the server's clock.
export function nextTime(p: Plan, now: Date): string {
	if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(p.time)) return ''
	const clock = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
	const passed = p.time <= clock
	if (p.every === 'day') return `${passed ? 'tomorrow' : 'today'}, ${p.time}`
	const today = (now.getDay() + 6) % 7
	const wanted = DAYS.findIndex(([d]) => d === p.day)
	const wait = (wanted - today + 7) % 7
	if (wait === 0 && !passed) return `today, ${p.time}`
	if (wait === 1) return `tomorrow, ${p.time}`
	return `${DAYS[wanted][1]}, ${p.time}`
}
