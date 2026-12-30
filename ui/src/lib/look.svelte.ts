export type Look = 'light' | 'dark' | 'system'

const computer = () => matchMedia('(prefers-color-scheme: dark)')

function saved(): Look {
	const theme = localStorage.getItem('theme')
	return theme === 'light' || theme === 'dark' ? theme : 'system'
}

export const look = $state({ choice: saved(), dark: false })

function show() {
	look.dark =
		look.choice === 'system' ? computer().matches : look.choice === 'dark'
	document.documentElement.classList.toggle('dark', look.dark)
}

export function chooseLook(choice: Look) {
	look.choice = choice
	if (choice === 'system') localStorage.removeItem('theme')
	else localStorage.setItem('theme', choice)
	show()
}

export function followComputer(): () => void {
	show()
	const media = computer()
	media.addEventListener('change', show)
	return () => media.removeEventListener('change', show)
}
