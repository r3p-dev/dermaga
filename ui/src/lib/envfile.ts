import type { EnvVarMetadata } from './types/api.js'

export interface EnvFileEntry {
	key: string
	value: string
	line: number
}

export interface EnvFileLineIssue {
	line: number
	reason: string
}

export interface EnvFileParseResult {
	entries: EnvFileEntry[]
	skipped: EnvFileLineIssue[]
	invalid: EnvFileLineIssue[]
}

export interface ClassifiedEnvEntry extends EnvFileEntry {
	status: 'new' | 'conflict' | 'set_by_project'
	/** For conflicts, preserves the existing key's runtime/build_time flags unless the user changes them. */
	runtime: boolean
	build_time: boolean
	/** True when the existing app entry is a reference (skipped by default in bulk merge). */
	isReference: boolean
}

export interface ClassifiedEnvResult {
	new: ClassifiedEnvEntry[]
	conflict: ClassifiedEnvEntry[]
	set_by_project: ClassifiedEnvEntry[]
	skipped: EnvFileLineIssue[]
	invalid: EnvFileLineIssue[]
}

const trimSpacesAndTabs = (s: string) => s.replace(/^[ \t]+|[ \t]+$/g, '')

const KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*$/

/**
 * Parses .env text using the exact rules shared with internal/envfile/envfile.go
 * (verified against internal/envfile/testdata/cases.json).
 * Error reasons are fixed strings and never echo line text, keys, or values.
 */
export function parseEnvFile(input: string): EnvFileParseResult {
	let normalized = input
	if (normalized.startsWith('\uFEFF')) {
		normalized = normalized.slice(1)
	}
	normalized = normalized.replaceAll('\r\n', '\n').replaceAll('\r', '\n')

	const lines = normalized.split('\n')
	const rawEntries: EnvFileEntry[] = []
	const skipped: EnvFileLineIssue[] = []
	const invalid: EnvFileLineIssue[] = []

	for (let i = 0; i < lines.length; i++) {
		const lineNo = i + 1
		if (lines[i].includes('\0')) {
			invalid.push({ line: lineNo, reason: 'invalid character in line' })
			continue
		}
		let trimmed = lines[i].replace(/^[ \t]+/, '')
		if (trimmed === '' || trimmed.startsWith('#')) {
			continue
		}
		if (trimmed.startsWith('export ') || trimmed.startsWith('export\t')) {
			trimmed = trimmed.slice('export'.length).replace(/^[ \t]+/, '')
		}

		const eq = trimmed.indexOf('=')
		if (eq < 0) {
			invalid.push({ line: lineNo, reason: "missing '=' separator" })
			continue
		}

		const key = trimSpacesAndTabs(trimmed.slice(0, eq))
		if (!KEY_RE.test(key)) {
			invalid.push({ line: lineNo, reason: 'invalid key name' })
			continue
		}

		const parsedVal = parseValue(trimmed.slice(eq + 1))
		if (parsedVal.reason !== null) {
			invalid.push({ line: lineNo, reason: parsedVal.reason })
			continue
		}
		rawEntries.push({ key, value: parsedVal.value, line: lineNo })
	}

	// Duplicate keys: last line wins; earlier lines are reported as skipped.
	const lastIdx = new Map<string, number>()
	for (let idx = 0; idx < rawEntries.length; idx++) {
		lastIdx.set(rawEntries[idx].key, idx)
	}
	const entries: EnvFileEntry[] = []
	for (let idx = 0; idx < rawEntries.length; idx++) {
		const entry = rawEntries[idx]
		if (lastIdx.get(entry.key) === idx) {
			entries.push(entry)
		} else {
			skipped.push({ line: entry.line, reason: 'duplicate key' })
		}
	}

	return { entries, skipped, invalid }
}

function parseValue(
	raw: string
): { value: string; reason: null } | { value: ''; reason: string } {
	const lead = raw.replace(/^[ \t]+/, '')
	if (lead === '') {
		return { value: '', reason: null }
	}
	if (lead[0] === '"' || lead[0] === "'") {
		const quote = lead[0]
		let out = ''
		let closed = false
		let rest = ''
		for (let i = 1; i < lead.length; i++) {
			const ch = lead[i]
			if (quote === '"' && ch === '\\' && i + 1 < lead.length) {
				const next = lead[i + 1]
				if (next === '"' || next === '\\') {
					out += next
					i++
					continue
				}
			}
			if (ch === quote) {
				closed = true
				rest = lead.slice(i + 1)
				break
			}
			out += ch
		}
		if (!closed) {
			return { value: '', reason: 'missing closing quote' }
		}
		const tail = rest.replace(/^[ \t]+/, '')
		if (tail !== '' && !tail.startsWith('#')) {
			return { value: '', reason: 'unexpected text after closing quote' }
		}
		return { value: out, reason: null }
	}

	// Unquoted: trim spaces; space/tab before '#' starts a comment.
	let val = raw
	for (let i = 1; i < val.length; i++) {
		if (val[i] === '#' && (val[i - 1] === ' ' || val[i - 1] === '\t')) {
			val = val.slice(0, i)
			break
		}
	}
	return { value: trimSpacesAndTabs(val), reason: null }
}

/**
 * Pure classifier for parsed bulk-paste entries against the current app/project variable metadata.
 */
export function classifyEnvEntries(
	parsed: EnvFileParseResult,
	existing: EnvVarMetadata[]
): ClassifiedEnvResult {
	const appByKey = new Map<string, EnvVarMetadata>()
	const projectKeys = new Set<string>()
	for (const meta of existing) {
		if (meta.source === 'project') {
			projectKeys.add(meta.key)
		} else {
			appByKey.set(meta.key, meta)
		}
	}

	const result: ClassifiedEnvResult = {
		new: [],
		conflict: [],
		set_by_project: [],
		skipped: [...parsed.skipped],
		invalid: [...parsed.invalid]
	}

	for (const entry of parsed.entries) {
		const own = appByKey.get(entry.key)
		if (own) {
			const isReference = Boolean(own.reference) || own.source === 'reference'
			result.conflict.push({
				...entry,
				status: 'conflict',
				runtime: own.runtime,
				build_time: own.build_time,
				isReference
			})
			continue
		}
		if (projectKeys.has(entry.key)) {
			result.set_by_project.push({
				...entry,
				status: 'set_by_project',
				runtime: true,
				build_time: false,
				isReference: false
			})
			continue
		}
		result.new.push({
			...entry,
			status: 'new',
			runtime: true,
			build_time: false,
			isReference: false
		})
	}

	return result
}
