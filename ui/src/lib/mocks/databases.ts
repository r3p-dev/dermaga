export interface DatabaseServiceDetail {
	id: string
	name: string
	engine: string
	image: string
	status: 'running' | 'stopped' | 'failed'
	host: string
	port: number
	database: string
	username: string
	connectionString: string
	storageUsedGb: number
	storageLimitGb: number
	memoryLimit: string
	cpuLimit: string
	linkedServices: { id: string; name: string; envVar: string }[]
	variables: { name: string; value: string; secret: boolean }[]
	logs: string[]
}

export const MOCK_DATABASES: DatabaseServiceDetail[] = [
	{
		id: 'db',
		name: 'db',
		engine: 'PostgreSQL 17 + PostGIS',
		image: 'postgis/postgis:17-3.5',
		status: 'running',
		host: 'db',
		port: 5432,
		database: 'umimaclean',
		username: 'umimaclean',
		connectionString: 'postgres://umimaclean:dermaga_db_secret@db:5432/umimaclean',
		storageUsedGb: 1.4,
		storageLimitGb: 10,
		memoryLimit: '1g',
		cpuLimit: '1.0',
		linkedServices: [
			{ id: 'web', name: 'web', envVar: 'DATABASE_URL' },
			{ id: 'worker', name: 'worker', envVar: 'DATABASE_URL' }
		],
		variables: [
			{ name: 'POSTGRES_DB', value: 'umimaclean', secret: false },
			{ name: 'POSTGRES_USER', value: 'umimaclean', secret: false },
			{ name: 'POSTGRES_PASSWORD', value: 'dermaga_db_secret', secret: true }
		],
		logs: [
			'2026-12-15 06:00:01.102 UTC [1] LOG:  starting PostgreSQL 17.2 on x86_64-pc-linux-gnu',
			'2026-12-15 06:00:01.189 UTC [1] LOG:  listening on IPv4 address "0.0.0.0", port 5432',
			'2026-12-15 06:00:01.245 UTC [1] LOG:  database system is ready to accept connections'
		]
	},
	{
		id: 'pg',
		name: 'pg',
		engine: 'PostgreSQL 17',
		image: 'postgres:17',
		status: 'running',
		host: 'pg',
		port: 5432,
		database: 'kapturae',
		username: 'kapturae',
		connectionString: 'postgres://kapturae:kapturae_secret@pg:5432/kapturae',
		storageUsedGb: 0.6,
		storageLimitGb: 10,
		memoryLimit: '512m',
		cpuLimit: '0.5',
		linkedServices: [
			{ id: 'gallery', name: 'gallery', envVar: 'DATABASE_URL' }
		],
		variables: [
			{ name: 'POSTGRES_DB', value: 'kapturae', secret: false },
			{ name: 'POSTGRES_USER', value: 'kapturae', secret: false },
			{ name: 'POSTGRES_PASSWORD', value: 'kapturae_secret', secret: true }
		],
		logs: [
			'2026-12-15 06:02:11.012 UTC [1] LOG:  database system is ready to accept connections'
		]
	}
]
