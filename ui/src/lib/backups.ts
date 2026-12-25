export interface BackupDestinationView {
	id: string
	name: string
	kind: 's3' | 'local'
	endpoint: string
	region: string
	bucket: string
	prefix: string
	has_credentials: boolean
	request_sse: boolean
	local_keep_days: number
	last_test_at?: string
	last_test_ok?: boolean
	last_test_warning?: string
	last_test_error?: string
	created_at: string
	updated_at: string
}

export interface BackupSchedule {
	database_id: string
	enabled: boolean
	schedule_kind: 'daily' | 'interval'
	daily_time: string
	interval_hours: number
	keep_count: number
	destination_ids: string[]
	updated_at: string
}

export interface BackupTarget {
	id: string
	run_id: string
	destination_id: string
	destination_name: string
	destination_kind: 's3' | 'local'
	status: 'running' | 'succeeded' | 'failed' | 'pruned'
	object_key: string
	error_message?: string
	pruned_at?: string
	created_at: string
}

export interface BackupRun {
	id: string
	database_id: string
	trigger: 'schedule' | 'manual'
	status: 'running' | 'succeeded' | 'failed'
	format: string
	encryption: string
	file_name: string
	size_bytes: number
	sha256: string
	error_message?: string
	started_at: string
	finished_at?: string
	targets: BackupTarget[]
}

export interface DatabaseBackupsResponse {
	schedule: BackupSchedule
	destinations: BackupDestinationView[]
	runs: BackupRun[]
	total: number
	limit: number
	offset: number
	local_backups_bytes: number
	busy_operation?: string
}

export interface S3DestinationInput {
	name: string
	endpoint: string
	region: string
	bucket: string
	prefix: string
	access_key: string
	secret_key: string
	request_sse: boolean
}

export interface TestDestinationResult {
	ok: boolean
	public_warning: boolean
	warning_message?: string
}

async function readError(res: Response, fallback: string): Promise<string> {
	const data = await res.json().catch(() => ({}))
	if (data?.fields && typeof data.fields === 'object') {
		const msgs = Object.values(data.fields).filter(Boolean)
		if (msgs.length > 0) return String(msgs[0])
	}
	return data?.error || fallback
}

export async function getDatabaseBackups(
	dbId: string,
	limit = 10,
	offset = 0
): Promise<DatabaseBackupsResponse> {
	const res = await fetch(
		`/api/databases/${encodeURIComponent(dbId)}/backups?limit=${limit}&offset=${offset}`
	)
	if (!res.ok) throw new Error(await readError(res, 'Failed to load backups'))
	return res.json()
}

export async function saveBackupSchedule(
	dbId: string,
	schedule: Omit<BackupSchedule, 'database_id' | 'updated_at'>
): Promise<BackupSchedule> {
	const res = await fetch(
		`/api/databases/${encodeURIComponent(dbId)}/backups/schedule`,
		{
			method: 'PUT',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(schedule)
		}
	)
	if (!res.ok) throw new Error(await readError(res, 'Failed to save schedule'))
	return res.json()
}

export async function runBackupNow(dbId: string): Promise<BackupRun> {
	const res = await fetch(
		`/api/databases/${encodeURIComponent(dbId)}/backups/run`,
		{ method: 'POST', headers: { 'Content-Type': 'application/json' } }
	)
	if (!res.ok) throw new Error(await readError(res, 'Failed to start backup'))
	return res.json()
}

export async function createBackupDestination(
	input: S3DestinationInput
): Promise<BackupDestinationView> {
	const res = await fetch('/api/backup-destinations', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(input)
	})
	if (!res.ok)
		throw new Error(await readError(res, 'Failed to add destination'))
	return res.json()
}

export async function updateLocalKeepDays(
	destId: string,
	days: number
): Promise<BackupDestinationView> {
	const res = await fetch(
		`/api/backup-destinations/${encodeURIComponent(destId)}`,
		{
			method: 'PATCH',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ local_keep_days: days })
		}
	)
	if (!res.ok)
		throw new Error(await readError(res, 'Failed to update retention'))
	return res.json()
}

export async function deleteBackupDestination(destId: string): Promise<void> {
	const res = await fetch(
		`/api/backup-destinations/${encodeURIComponent(destId)}`,
		{ method: 'DELETE' }
	)
	if (!res.ok)
		throw new Error(await readError(res, 'Failed to delete destination'))
}

export async function testBackupDestination(
	destId: string
): Promise<TestDestinationResult> {
	const res = await fetch(
		`/api/backup-destinations/${encodeURIComponent(destId)}/test`,
		{ method: 'POST', headers: { 'Content-Type': 'application/json' } }
	)
	if (!res.ok) throw new Error(await readError(res, 'Connection test failed'))
	return res.json()
}

export async function restoreFromBackup(
	dbId: string,
	runId: string,
	targetId: string,
	confirmName: string,
	clean = true
): Promise<{ status: string; output?: string }> {
	const res = await fetch(
		`/api/databases/${encodeURIComponent(dbId)}/backups/${encodeURIComponent(runId)}/targets/${encodeURIComponent(targetId)}/restore`,
		{
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ confirm_name: confirmName, clean })
		}
	)
	if (!res.ok) throw new Error(await readError(res, 'Restore failed'))
	return res.json()
}

export function backupDownloadUrl(
	dbId: string,
	runId: string,
	targetId: string
): string {
	return `/api/databases/${encodeURIComponent(dbId)}/backups/${encodeURIComponent(runId)}/targets/${encodeURIComponent(targetId)}/download`
}
