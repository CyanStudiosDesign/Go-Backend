import tailwindcss from '@tailwindcss/vite';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},

			adapter: adapter({ pages: '../web/dist', assets: '../web/dist', fallback: 'index.html' })
		})
	],
	server: {
		proxy: {
			'/admin': 'http://127.0.0.1:8080',
			'/api': 'http://127.0.0.1:8080',
			'/auth': 'http://127.0.0.1:8080',
			'/tables': 'http://127.0.0.1:8080',
			'/health': 'http://127.0.0.1:8080'
		}
	}
});
