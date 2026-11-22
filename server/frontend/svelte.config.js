import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
	preprocess: vitePreprocess(),
	kit: {
		// The controller binary embeds this build directly (cmd/controller's
		// go:embed) and serves it same-origin alongside /api/*+/a/* - see
		// Overview.md. Not a separate frontend-server process/module like
		// server/example/'s reference layout.
		adapter: adapter({
			pages: '../backend/web/dist',
			assets: '../backend/web/dist',
			fallback: 'index.html', // pure client-rendered SPA routing
			precompress: false,
			strict: true
		}),
		alias: {
			$shadcn: './shadcn',
			'$shadcn/*': './shadcn/*'
		}
	}
};

export default config;
