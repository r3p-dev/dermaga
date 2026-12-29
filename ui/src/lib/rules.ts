// The security headers that have a plain name in the panel, with the value dermaga starts with
// (DefaultHeaders in internal/traefik/spec.go).
export const BROWSER_RULES = [
	{
		header: 'Strict-Transport-Security',
		title: 'Always use the secure connection',
		value: 'max-age=31536000; includeSubDomains'
	},
	{
		header: 'X-Content-Type-Options',
		title: 'Do not guess file types',
		value: 'nosniff'
	},
	{
		header: 'X-Frame-Options',
		title: 'Other websites cannot show yours inside theirs',
		value: 'SAMEORIGIN'
	},
	{
		header: 'Referrer-Policy',
		title: 'Do not tell other websites the full page address',
		value: 'strict-origin-when-cross-origin'
	}
] as const
