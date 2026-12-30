export interface LogLine {
	time: string // "16:02:11"; "" when the line has none
	text: string
	level: 'plain' | 'ok' | 'warn' | 'err'
}

const STAMP =
	/^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?)(Z|[+-]\d\d:?\d\d) (.*)$/
const UNIT = /^\S+ [^\s[]+\[\d+\]: /

const clock = (iso: string) => {
	const d = new Date(iso)
	return [d.getHours(), d.getMinutes(), d.getSeconds()]
		.map((n) => String(n).padStart(2, '0'))
		.join(':')
}

function levelOf(text: string): LogLine['level'] {
	if (text.startsWith('✓')) return 'ok'
	if (/\b(?:error|fatal|panic|critical|failed|exception)\b/i.test(text))
		return 'err'
	if (/\bwarn(?:ing)?\b|· (?:answered [345]|no answer)/i.test(text))
		return 'warn'
	return 'plain'
}

// A line of the journal ("2026-12-23T16:02:11+0700 host app[12]: text") or of a build log
// ("2026-12-23T09:02:11Z ==> text"). Lines from before 0.18 have no time.
export function parseLine(raw: string): LogLine {
	const m = STAMP.exec(raw)
	let text = raw
	let time = ''
	if (m) {
		text = m[3]
		if (m[2] === 'Z') time = clock(`${m[1]}Z`)
		else {
			time = clock(m[1] + m[2].replace(/^(...)(\d\d)$/, '$1:$2'))
			text = text.replace(UNIT, '')
		}
	}
	text = text.replace(/^==> /, '')
	return { time, text, level: levelOf(text) }
}

export const parseLines = (text: string): LogLine[] =>
	text
		.split('\n')
		.filter((l) => l !== '')
		.map(parseLine)
		.map((l, i, all) => {
			// The stack under an error belongs to it.
			if (/^\s*at /.test(l.text) && all[i - 1]?.level === 'err') l.level = 'err'
			return l
		})

// The last line that reads like an error, as a quote on the page of a failed version.
export const lastError = (lines: LogLine[]) =>
	lines.findLast(
		(l) => l.level === 'err' && !l.text.startsWith('Deployment failed')
	)?.text ?? ''

export function downloadText(name: string, lines: LogLine[]): void {
	const text = lines.map((l) => [l.time, l.text].filter(Boolean).join(' '))
	const url = URL.createObjectURL(
		new Blob([text.join('\n') + '\n'], { type: 'text/plain' })
	)
	const a = Object.assign(document.createElement('a'), {
		href: url,
		download: name
	})
	a.click()
	URL.revokeObjectURL(url)
}
