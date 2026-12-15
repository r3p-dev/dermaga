export interface VolumeMount {
	id: string
	name: string
	mountPath: string
	size: string
}

export const MOCK_VOLUMES: VolumeMount[] = [
	{
		id: 'vol-uploads',
		name: 'uploads-data',
		mountPath: '/app/uploads',
		size: '1.2 GB'
	}
]
