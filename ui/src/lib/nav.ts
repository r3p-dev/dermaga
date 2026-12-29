import {
	Activity,
	Folder,
	Globe,
	House,
	Server,
	SlidersHorizontal,
	Upload
} from '@lucide/svelte'

const under = (path: string, bases: string[]) =>
	bases.some((base) => path === base || path.startsWith(`${base}/`))

// One list for the sidebar, the icon rail and the phone bar.
export const NAV = [
	{
		href: '/',
		label: 'Home',
		icon: House,
		active: (path: string) => path === '/'
	},
	{
		href: '/projects',
		label: 'Projects',
		icon: Folder,
		active: (path: string) => under(path, ['/projects', '/apps', '/databases'])
	},
	{
		href: '/deployments',
		label: 'Deployments',
		icon: Upload,
		active: (path: string) => under(path, ['/deployments'])
	},
	{
		href: '/domains',
		label: 'Domains',
		icon: Globe,
		active: (path: string) => under(path, ['/domains'])
	},
	{
		href: '/activity',
		label: 'Activity',
		icon: Activity,
		active: (path: string) => under(path, ['/activity'])
	},
	{
		href: '/server',
		label: 'Server',
		icon: Server,
		active: (path: string) => under(path, ['/server'])
	},
	{
		href: '/settings',
		label: 'Settings',
		icon: SlidersHorizontal,
		active: (path: string) => under(path, ['/settings'])
	}
] as const

export type NavEntry = (typeof NAV)[number]
