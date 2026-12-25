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
