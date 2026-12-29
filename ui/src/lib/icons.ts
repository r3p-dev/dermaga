// The canvas draws its own icons on a 24 px grid. Pages use these, not lucide.
export const ICONS = {
	close: '<path d="M6 6l12 12M18 6 6 18"/>',
	globe:
		'<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',
	plus: '<path d="M12 5v14M5 12h14"/>',
	folder:
		'<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
	'chevron-right': '<path d="m9 6 6 6-6 6"/>',
	sliders:
		'<path d="M4 7h10M18 7h2M4 17h2M10 17h10"/><circle cx="16" cy="7" r="2"/><circle cx="8" cy="17" r="2"/>',
	database:
		'<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>',
	upload:
		'<path d="M12 15V4M7 9l5-5 5 5"/><path d="M5 15v3a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-3"/>',
	server:
		'<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>',
	check: '<path d="m5 12 5 5 9-10"/>',
	bell: '<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z"/><path d="M10 21h4"/>',
	activity: '<path d="M3 12h4l3-7 4 14 3-7h4"/>',
	home: '<path d="M4 11 12 4l8 7v8a1 1 0 0 1-1 1h-4v-6H9v6H5a1 1 0 0 1-1-1z"/>',
	'sign-out': '<path d="M10 4H5v16h5M14 8l4 4-4 4M18 12H9"/>',
	key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 8-8M16 7l3 3"/>',
	search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>',
	moon: '<path d="M20 14A8 8 0 1 1 10 4a6.5 6.5 0 0 0 10 10z"/>',
	copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a1 1 0 0 1 1-1h10"/>',
	download: '<path d="M12 4v11M7 10l5 5 5-5M5 20h14"/>',
	trash: '<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>',
	alert: '<path d="M12 8v5M12 16.5h.01"/><circle cx="12" cy="12" r="9"/>',
	pencil: '<path d="M4 20h4L19 9l-4-4L4 16z"/>',
	back: '<path d="M4 4v6h6"/><path d="M4.5 10A8 8 0 1 1 4 14"/>',
	more: '<path d="M5 12h.01M12 12h.01M19 12h.01"/>',
	'chevron-down': '<path d="m6 9 6 6 6-6"/>',
	external: '<path d="M7 17 17 7M9 7h8v8"/>',
	lock: '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>',
	box: '<path d="M21 8 12 3 3 8v8l9 5 9-5z"/><path d="m3 8 9 5 9-5M12 13v8"/>',
	code: '<path d="m8 8-4 4 4 4M16 8l4 4-4 4M14 5l-4 14"/>',
	clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
	'chevron-left': '<path d="m15 6-6 6 6 6"/>',
	'add-files': '<path d="M12 16V5M7 10l5-5 5 5M5 20h14"/>',
	phone:
		'<rect x="7" y="3" width="10" height="18" rx="2"/><path d="M11 18h2"/>',
	github:
		'<path d="M9 19c-4 1.5-4-2-6-2.5M15 21v-3.5c0-1 .1-1.4-.5-2 2.8-.3 5.5-1.4 5.5-6a4.6 4.6 0 0 0-1.3-3.2 4.2 4.2 0 0 0-.1-3.2s-1-.3-3.4 1.3a11.6 11.6 0 0 0-6 0C6.8 2.8 5.8 3.1 5.8 3.1a4.2 4.2 0 0 0-.1 3.2A4.6 4.6 0 0 0 4.4 9.5c0 4.6 2.7 5.7 5.5 6-.6.6-.6 1.2-.5 2V21"/>',
	file: '<path d="M6 3h8l5 5v13H6z"/><path d="M14 3v5h5"/>',
	menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
	computer:
		'<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>',
	mail: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m4 7 8 6 8-6"/>',
	user: '<circle cx="12" cy="8" r="4"/><path d="M5 20a7 7 0 0 1 14 0"/>',
	minus: '<path d="M5 12h14"/>'
} as const

export type IconName = keyof typeof ICONS
