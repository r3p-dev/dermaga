export interface ProjectServiceRef {
	id: string
	name: string
	kind: 'git' | 'docker' | 'database'
	status: 'running' | 'deploying' | 'failed' | 'stopped'
	domain?: string
}

export interface ProjectSummary {
	id: string
	name: string
	description: string
	color: string
	environment: string
	services: ProjectServiceRef[]
	domains: string[]
	lastDeployRelative: string
	lastCommit?: string
	status: 'running' | 'deploying' | 'failed' | 'stopped'
}

export interface RecentDeploymentSummary {
	id: string
	projectId: string
	projectName: string
	serviceName: string
	commit: string
	branch: string
	status: 'running' | 'deploying' | 'failed' | 'stopped'
	slot: 'blue' | 'green'
	duration: string
	relativeTime: string
}

export const MOCK_PROJECTS: ProjectSummary[] = [
	{
		id: 'umimaclean',
		name: 'umimaclean',
		description: 'Thesis app · PostGIS, uploads, routing',
		color: '#7c78ee',
		environment: 'production',
		services: [
			{ id: 'web', name: 'web', kind: 'git', status: 'deploying', domain: 'umimaclean.r3p.dev' },
			{ id: 'worker', name: 'worker', kind: 'docker', status: 'running' },
			{ id: 'db', name: 'db', kind: 'database', status: 'running' }
		],
		domains: ['umimaclean.r3p.dev'],
		lastDeployRelative: 'Deploying now',
		lastCommit: 'a3f9c21',
		status: 'deploying'
	},
	{
		id: 'portfolio',
		name: 'portfolio',
		description: 'Personal site',
		color: '#2f9e8f',
		environment: 'production',
		services: [
			{ id: 'site', name: 'site', kind: 'git', status: 'running', domain: 'r3p.dev' }
		],
		domains: ['r3p.dev', 'www.r3p.dev'],
		lastDeployRelative: '2 days ago',
		lastCommit: 'e81b0d4',
		status: 'running'
	},
	{
		id: 'kapturae',
		name: 'kapturae',
		description: 'Photo gallery',
		color: '#d08a2e',
		environment: 'production',
		services: [
			{ id: 'gallery', name: 'gallery', kind: 'git', status: 'running', domain: 'kapturae.r3p.dev' },
			{ id: 'pg', name: 'pg', kind: 'database', status: 'running' }
		],
		domains: ['kapturae.r3p.dev'],
		lastDeployRelative: '6 days ago',
		lastCommit: '4c12f9a',
		status: 'running'
	}
]

export const MOCK_RECENT_DEPLOYMENTS: RecentDeploymentSummary[] = [
	{
		id: '48',
		projectId: 'umimaclean',
		projectName: 'umimaclean',
		serviceName: 'web',
		commit: 'a3f9c21',
		branch: 'main',
		status: 'deploying',
		slot: 'green',
		duration: '0m 42s',
		relativeTime: 'just now'
	},
	{
		id: '47',
		projectId: 'portfolio',
		projectName: 'portfolio',
		serviceName: 'site',
		commit: 'e81b0d4',
		branch: 'main',
		status: 'running',
		slot: 'blue',
		duration: '1m 08s',
		relativeTime: '2 days ago'
	},
	{
		id: '46',
		projectId: 'kapturae',
		projectName: 'kapturae',
		serviceName: 'gallery',
		commit: '4c12f9a',
		branch: 'main',
		status: 'running',
		slot: 'green',
		duration: '0m 54s',
		relativeTime: '6 days ago'
	}
]
