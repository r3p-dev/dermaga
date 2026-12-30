import { getContext, setContext } from 'svelte'
import type {
	AppDetailResponse,
	AppSummary,
	UpdateAppSettingsRequest
} from '#lib/types/api.js'

export interface AppWorkspace {
	readonly app: AppDetailResponse
	readonly base: string
	refresh: () => Promise<void>
}

const KEY = 'appWorkspace'

export const setAppWorkspace = (value: AppWorkspace) => setContext(KEY, value)
export const appWorkspace = () => getContext<AppWorkspace>(KEY)

// The lists work with a summary; the page of one app has the same fields and its newest version.
export const asSummary = (app: AppDetailResponse): AppSummary => ({
	...app,
	last_deployment: app.deployments[0]
})

// Saving one setting sends all of them; the ones that may be left out stay as they are.
export const settingsOf = (
	app: AppDetailResponse
): UpdateAppSettingsRequest => ({
	branch: app.branch,
	containerfile_path: app.containerfile_path,
	build_context: app.build_context,
	port: app.port,
	health_type: app.health_type,
	health_path: app.health_path,
	health_cmd: app.health_cmd,
	health_timeout_sec: app.health_timeout_sec,
	health_consecutive: app.health_consecutive,
	health_interval_sec: app.health_interval_sec,
	health_try_timeout_sec: app.health_try_timeout_sec,
	memory_limit: app.memory_limit,
	cpu_limit: app.cpu_limit,
	pids_limit: app.pids_limit,
	read_only_root: app.read_only_root,
	add_capabilities: app.add_capabilities ?? []
})

export function bytes(n: number): string {
	const units = ['B', 'KB', 'MB', 'GB', 'TB']
	let i = 0
	while (n >= 1000 && i < units.length - 1) {
		n /= 1000
		i++
	}
	return `${n < 10 && i > 1 ? Math.round(n * 10) / 10 : Math.round(n)} ${units[i]}`
}

// "212MB / 512MB" and "3.20%" come from Podman as text.
const SIZE: Record<string, number> = {
	B: 1,
	KB: 1e3,
	KIB: 1024,
	MB: 1e6,
	MIB: 1024 ** 2,
	GB: 1e9,
	GIB: 1024 ** 3
}
function parseSize(text: string): number | null {
	const m = /^([\d.]+)\s*([KMG]?I?B)$/.exec(text.trim().toUpperCase())
	return m ? Number(m[1]) * SIZE[m[2]] : null
}

export function memoryUse(
	usage: string | undefined
): { text: string; percent: number } | null {
	const [used, limit] = (usage ?? '').split('/').map(parseSize)
	if (!used || !limit) return null
	const [a, b] = [bytes(used), bytes(limit)]
	const unit = b.split(' ')[1]
	return {
		text: a.endsWith(` ${unit}`)
			? `${a.split(' ')[0]} of ${b}`
			: `${a} of ${b}`,
		percent: Math.min(100, (100 * used) / limit)
	}
}

// Podman counts one processor as 100 %; the page counts what this app may use as 100 %.
export function processorUse(
	percent: string | undefined,
	cpuLimit: string
): number | null {
	const used = Number.parseFloat(percent ?? '')
	if (Number.isNaN(used)) return null
	return Math.min(100, used / (Number.parseFloat(cpuLimit) || 1))
}

// Podman writes "512m" and "1.0"; the page says "512 MB" and "1 core".
export function sizeWords(limit: string): string {
	const m = /^(\d+)([kmg]?)$/i.exec(limit)
	if (!m) return limit
	return `${m[1]} ${m[2] ? `${m[2].toUpperCase()}B` : 'B'}`
}
export function sizeLimit(words: string): string | null {
	const m = /^([1-9]\d*(?:\.\d+)?)\s*([kmg])(?:i?b)?$/i.exec(words.trim())
	if (!m) return null
	const [n, unit] = [Number(m[1]), m[2].toLowerCase()]
	if (Number.isInteger(n)) return `${n}${unit}`
	return unit === 'g' ? `${Math.round(n * 1024)}m` : null
}
export function coreWords(limit: string): string {
	const n = Number(limit)
	return n > 0 ? `${n} ${n === 1 ? 'core' : 'cores'}` : limit
}
export function coreLimit(words: string): string | null {
	const m = /^(\d+(?:\.\d+)?)\s*(?:cores?)?$/i.exec(words.trim())
	return m && Number(m[1]) > 0 ? String(Number(m[1])) : null
}
export function secondsOf(words: string): number | null {
	const m = /^([1-9]\d*)\s*(?:s|sec|seconds?)?$/i.exec(words.trim())
	return m ? Number(m[1]) : null
}
