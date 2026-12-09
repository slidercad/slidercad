import shared from '../prettier.config.mjs';

/** @type {import('prettier').Config} */
export default {
	...shared,
	// prettier-plugin-tailwindcss must come last.
	plugins: ['prettier-plugin-svelte', 'prettier-plugin-tailwindcss'],
	tailwindStylesheet: './src/styles.css',
};
