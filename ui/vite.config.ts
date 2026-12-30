import { sveltekit } from '@sveltejs/kit/vite'
import adapter from '@sveltejs/adapter-static'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vite'
import { mockApiPlugin } from './mock/plugin.js'

export default defineConfig({
	plugins: [
		mockApiPlugin(),
		tailwindcss(),
		sveltekit({
			adapter: adapter({
				pages: 'build',
				assets: 'build',
				fallback: 'index.html',
				precompress: false,
				strict: true
			})
		})
	]
})
