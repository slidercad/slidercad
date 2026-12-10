import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';

const devPort = Number(process.env.WAILS_VITE_PORT) || 9245;
const nodeMajor = Number(process.versions.node.split('.')[0]);
const vitestExecArgv = nodeMajor >= 25 ? ['--no-experimental-webstorage'] : [];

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
	plugins: [svelte(), tailwindcss(), Icons({ compiler: 'svelte' })],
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
