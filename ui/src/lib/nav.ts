const under = (path: string, bases: string[]) =>
	bases.some((base) => path === base || path.startsWith(`${base}/`))

// One list for the sidebar, the icon rail and the phone bar.
export const NAV = [
	{
		href: '/',
		label: 'Home',
		icon: 'home',
		active: (path: string) => path === '/'
	},
	{
		href: '/projects',
		label: 'Projects',
		icon: 'folder',
		active: (path: string) =>
			path !== '/apps/new' &&
			under(path, ['/projects', '/apps', '/databases', '/deployments']) &&
			path !== '/deployments'
	},
	{
		href: '/deployments',
		label: 'Deployments',
		icon: 'upload',
		active: (path: string) => path === '/deployments'
	},
	{
		href: '/domains',
		label: 'Domains',
		icon: 'globe',
		active: (path: string) => under(path, ['/domains'])
	},
	{
		href: '/activity',
		label: 'Activity',
		icon: 'activity',
		active: (path: string) => under(path, ['/activity'])
	},
	{
		href: '/server',
		label: 'Server',
		icon: 'server',
		active: (path: string) => under(path, ['/server'])
	},
	{
		href: '/settings',
		label: 'Settings',
		icon: 'sliders',
		active: (path: string) => under(path, ['/settings'])
	}
] as const

export type NavEntry = (typeof NAV)[number]
