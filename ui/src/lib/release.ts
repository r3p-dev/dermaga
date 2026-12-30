const plain = (s: string) =>
	s
		.replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
		.replace(/\*\*|`/g, '')
		.trim()

/** What is new, one line each: the bullets of the release notes, without the "Upgrade" part. */
export function newThings(notes: string): string[] {
	const out: string[] = []
	let skip = false
	for (const line of notes.split('\n')) {
		const heading = /^#+\s*(.+?)\s*$/.exec(line)
		if (heading) skip = /^upgrade$/i.test(heading[1])
		else if (skip) continue
		else if (/^[-*] /.test(line)) out.push(line.slice(2))
		else if (/^\s+\S/.test(line) && out.length > 0)
			out[out.length - 1] += ` ${line.trim()}`
	}
	return out.map((text) => {
		// "**Short name:** the long story" says enough with its short name.
		const name = /^\*\*(.+?):?\*\*/.exec(text)
		return plain(name ? name[1].replace(/:$/, '') : text)
	})
}

export const versionWords = (tag: string) => tag.replace(/^v(?=\d)/, '')

/** "Firefox on Linux" from a user agent. */
export function deviceOf(agent: string): {
	name: string
	browser: string
	phone: boolean
} {
	const has = (re: RegExp) => re.test(agent)
	const browser = has(/Edg/)
		? 'Edge'
		: has(/OPR\//)
			? 'Opera'
			: has(/Firefox|FxiOS/)
				? 'Firefox'
				: has(/Chrome|CriOS/)
					? 'Chrome'
					: has(/Safari/)
						? 'Safari'
						: ''
	const name = has(/iPhone/)
		? 'iPhone'
		: has(/iPad/)
			? 'iPad'
			: has(/Android/)
				? 'Android device'
				: has(/Windows/)
					? 'Windows computer'
					: has(/Mac OS X|Macintosh/)
						? 'Mac'
						: has(/CrOS/)
							? 'Chromebook'
							: has(/Linux/)
								? 'Linux computer'
								: 'Unknown device'
	return { name, browser, phone: has(/iPhone|Android/) }
}
