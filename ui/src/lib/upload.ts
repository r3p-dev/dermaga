import {
	createUpload,
	completeUpload,
	getUpload,
	putUploadPart
} from './api.js'
import type { CreateUploadRequest, UploadInfo } from './types/api.js'

// Resumable chunked upload helper (VOL-9, DB-10).
// Parts start at 10 MiB and adapt down to 1 MiB if a part is slow or times out under Traefik's 60 s read limit.

export const MIN_PART_BYTES = 1 * 1024 * 1024
export const DEFAULT_PART_BYTES = 10 * 1024 * 1024

export async function sha256Hex(
	data: ArrayBuffer | Uint8Array
): Promise<string> {
	const buf =
		data instanceof Uint8Array
			? data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength)
			: data
	const digest = await crypto.subtle.digest('SHA-256', buf as ArrayBuffer)
	return Array.from(new Uint8Array(digest))
		.map((b) => b.toString(16).padStart(2, '0'))
		.join('')
}

export function formatBytes(bytes: number): string {
	if (!bytes || bytes <= 0) return '0 B'
	if (bytes < 1024) return `${bytes} B`
	if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} KiB`
	if (bytes < 1073741824) return `${(bytes / 1048576).toFixed(1)} MiB`
	return `${(bytes / 1073741824).toFixed(2)} GiB`
}

export function nextAdaptivePartSize(
	current: number,
	elapsedMs: number,
	hadTimeout: boolean
): number {
	if (hadTimeout || elapsedMs > 20_000) {
		return Math.max(MIN_PART_BYTES, Math.floor(current / 2))
	}
	return current
}

// Pre-check refusals happen before volextract writes anything into the volume.
export function isPreCheckUnpackError(msg: string): boolean {
	const low = msg.toLowerCase()
	return (
		low.includes('refused:') ||
		low.includes('not a gzip file:') ||
		low.includes('unknown format') ||
		low.includes('reading the archive:')
	)
}

export function isPartialUnpackError(msg: string): boolean {
	if (isPreCheckUnpackError(msg)) {
		return false
	}
	const low = msg.toLowerCase()
	return (
		low.includes('writing ') ||
		low.includes('replacing ') ||
		low.includes('creating folder ') ||
		low.includes('stopped:') ||
		low.includes('disk') ||
		low.includes('free space') ||
		low.includes('extract') ||
		low.includes('unpacking')
	)
}

type What = Omit<CreateUploadRequest, 'file_name' | 'file_size' | 'file_mtime'>

// Sends a file in parts and asks the server to use it. The server answers with an upload that was
// interrupted before when it is the same file, so this also continues one.
export async function sendFile(
	file: File,
	what: What,
	signal: AbortSignal,
	onProgress: (u: UploadInfo) => void
): Promise<UploadInfo | null> {
	const u = await createUpload({
		...what,
		file_name: file.name,
		file_size: file.size,
		file_mtime: new Date(file.lastModified).toISOString()
	})
	onProgress(u)
	let part = Math.min(
		DEFAULT_PART_BYTES,
		u.part_max_bytes || DEFAULT_PART_BYTES
	)
	let offset = u.received
	while (offset < file.size) {
		if (signal.aborted) return null
		const bytes = new Uint8Array(
			await file.slice(offset, offset + part).arrayBuffer()
		)
		const sum = await sha256Hex(bytes)
		const started = performance.now()
		try {
			offset = (await putUploadPart(u.id, offset, bytes, sum, signal)).received
			part = nextAdaptivePartSize(part, performance.now() - started, false)
		} catch (err) {
			if (signal.aborted) return null
			const { status = 0, received } = err as Error & {
				status?: number
				received?: number
			}
			if (status === 409 && typeof received === 'number') offset = received
			else {
				const smaller = nextAdaptivePartSize(part, 0, true)
				if ([400, 401, 403, 404, 413, 507].includes(status) || smaller === part)
					throw err
				part = smaller
			}
		}
		onProgress({ ...u, received: offset })
	}
	if (signal.aborted) return null
	return completeUpload(u.id)
}

// The server unpacks or restores on its own; this waits until it is ready.
export async function waitForUpload(
	id: string,
	onProgress: (u: UploadInfo) => void
): Promise<UploadInfo | null> {
	// A restore may take an hour; the server ends it by then.
	for (let i = 0; i < 3700; i++) {
		try {
			const u = await getUpload(id)
			onProgress(u)
			if (['done', 'failed', 'cancelled'].includes(u.status)) return u
		} catch {
			// One missed answer is not a failed upload.
		}
		await new Promise((r) => setTimeout(r, 1000))
	}
	return null
}
