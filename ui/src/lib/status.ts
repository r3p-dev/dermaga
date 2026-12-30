export type DeploymentStatus =
	| 'queued'
	| 'building'
	| 'starting'
	| 'probing'
	| 'switching'
	| 'active'
	| 'inactive'
	| 'rolled_back'
	| 'failed'
	| 'cancelled'
	| 'superseded'

export type StatusTone = 'ok' | 'warn' | 'err' | 'muted'
export type LegacyBadgeStatus =
	'running' | 'deploying' | 'failed' | 'stopped' | 'queued'

export interface DeploymentStatusMeta {
	status: string
	label: string
	tone: StatusTone
	badge: LegacyBadgeStatus
	inProgress: boolean
	live: boolean
	pulse: boolean
}

export const DEPLOYMENT_STATUSES: readonly DeploymentStatus[] = [
	'queued',
	'building',
	'starting',
	'probing',
	'switching',
	'active',
	'inactive',
	'rolled_back',
	'failed',
	'cancelled',
	'superseded'
] as const

export const DEPLOYMENT_STATUS_MAP: Record<
	DeploymentStatus,
	DeploymentStatusMeta
> = {
	queued: {
		status: 'queued',
		label: 'Queued',
		tone: 'muted',
		badge: 'queued',
		inProgress: true,
		live: false,
		pulse: true
	},
	building: {
		status: 'building',
		label: 'Building',
		tone: 'warn',
		badge: 'deploying',
		inProgress: true,
		live: false,
		pulse: true
	},
	starting: {
		status: 'starting',
		label: 'Starting',
		tone: 'warn',
		badge: 'deploying',
		inProgress: true,
		live: false,
		pulse: true
	},
	probing: {
		status: 'probing',
		label: 'Checking health',
		tone: 'warn',
		badge: 'deploying',
		inProgress: true,
		live: false,
		pulse: true
	},
	switching: {
		status: 'switching',
		label: 'Switching traffic',
		tone: 'warn',
		badge: 'deploying',
		inProgress: true,
		live: false,
		pulse: true
	},
	active: {
		status: 'active',
		label: 'Live',
		tone: 'ok',
		badge: 'running',
		inProgress: false,
		live: true,
		pulse: false
	},
	inactive: {
		status: 'inactive',
		label: 'Previous release',
		tone: 'muted',
		badge: 'stopped',
		inProgress: false,
		live: false,
		pulse: false
	},
	rolled_back: {
		status: 'rolled_back',
		label: 'Rolled back',
		tone: 'muted',
		badge: 'stopped',
		inProgress: false,
		live: false,
		pulse: false
	},
	failed: {
		status: 'failed',
		label: 'Failed',
		tone: 'err',
		badge: 'failed',
		inProgress: false,
		live: false,
		pulse: false
	},
	cancelled: {
		status: 'cancelled',
		label: 'Cancelled',
		tone: 'muted',
		badge: 'stopped',
		inProgress: false,
		live: false,
		pulse: false
	},
	superseded: {
		status: 'superseded',
		label: 'Superseded',
		tone: 'muted',
		badge: 'stopped',
		inProgress: false,
		live: false,
		pulse: false
	}
}

export function getDeploymentStatus(status: string): DeploymentStatusMeta {
	const raw = status.trim()
	const key = raw.toLowerCase() as DeploymentStatus
	const meta = Object.prototype.hasOwnProperty.call(DEPLOYMENT_STATUS_MAP, key)
		? DEPLOYMENT_STATUS_MAP[key]
		: undefined
	if (!meta) {
		return {
			status: raw || 'unknown',
			label: raw || 'Unknown',
			tone: 'muted',
			badge: 'stopped',
			inProgress: false,
			live: false,
			pulse: false
		}
	}
	return meta
}

export function isDeploymentInProgress(status: string): boolean {
	return getDeploymentStatus(status).inProgress
}
