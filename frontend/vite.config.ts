import { readFile } from 'node:fs/promises';
import type { Plugin } from 'vite';
import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';
import { DEV_FAVICON_PATH, tintDevFavicon } from './src/lib/devFavicon';

const devPort = Number(process.env.WAILS_VITE_PORT) || 9245;
const nodeMajor = Number(process.versions.node.split('.')[0]);
const vitestExecArgv = nodeMajor >= 25 ? ['--no-experimental-webstorage'] : [];

const FAVICON_PATH = '/favicon.svg';

/** Gives the dev server an orange favicon, made from the release one. Production builds do not run it. */
function devFavicon(): Plugin {
	return {
		name: 'slidercad-dev-favicon',
		apply: 'serve',
		transformIndexHtml: (html) => html.replace(`href="${FAVICON_PATH}"`, `href="${DEV_FAVICON_PATH}"`),
		configureServer(server) {
			server.middlewares.use(async (req, res, next) => {
				const path = req.url?.split('?')[0];
				if (req.method !== 'GET' || (path !== DEV_FAVICON_PATH && path !== FAVICON_PATH)) return next();
				try {
					const svg = await readFile(new URL('./public/favicon.svg', import.meta.url), 'utf8');
					res.setHeader('Content-Type', 'image/svg+xml; charset=utf-8');
					res.setHeader('Cache-Control', 'no-store');
					res.end(tintDevFavicon(svg));
				} catch (error) {
					next(error);
				}
			});
		},
	};
}

export default defineConfig({
	server: {
		host: '127.0.0.1',
		port: devPort,
		strictPort: true,
		cors: {
			origin: /^(?:https?|wails):\/\/(?:(?:[^:]+\.)?localhost|127\.0\.0\.1|\[::1\])(?::\d+)?$/,
		},
		hmr: {
			protocol: 'ws',
			host: '127.0.0.1',
			port: devPort,
		},
	},
	// Icons are imported as components (`~icons/lucide/<name>`) and compiled into
	// inline SVG at build time: only icons in use are bundled, and nothing is
	// fetched at runtime, which the CSP (connect-src 'self') and offline use require.
	plugins: [svelte(), tailwindcss(), Icons({ compiler: 'svelte' }), devFavicon()],
	resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
	build: {
		outDir: 'dist',
		emptyOutDir: true,
	},
	test: {
		environment: 'happy-dom',
		include: ['src/**/*.test.ts'],
		poolOptions: {
			forks: { execArgv: vitestExecArgv },
			threads: { execArgv: vitestExecArgv },
		},
	},
});
