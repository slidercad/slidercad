import { defineConfig } from '@playwright/test';

/** Browser tests of the whole app. See "UI tests" in docs/CONTRIBUTING.md. */
export default defineConfig({
	testDir: './ui-tests',
	testMatch: '**/*.ui.ts',
	// Checks written for one change stay out of the full run; name one to run it.
	testIgnore: process.argv.some((arg) => arg.includes('scratch')) ? [] : '**/scratch/**',
	globalSetup: './ui-tests/build.ts',
	outputDir: './ui-tests/results',
	// On GitHub, a failure is also an annotation on the run.
	reporter: process.env.CI ? [['list'], ['github']] : 'list',
	forbidOnly: Boolean(process.env.CI),
	// Each test starts its own server and Python worker.
	workers: 2,
	timeout: 60_000,
	expect: { timeout: 15_000 },
	use: {
		// The Chrome already installed, so nothing is downloaded.
		channel: 'chrome',
		viewport: { width: 1400, height: 900 },
		screenshot: 'only-on-failure',
		// Panes are measured as soon as they are dropped, not while they slide.
		contextOptions: { reducedMotion: 'reduce' },
		launchOptions: {
			args: ['--enable-unsafe-swiftshader'],
			// Playwright hides scrollbars, but panes lay out around theirs.
			ignoreDefaultArgs: ['--hide-scrollbars'],
		},
	},
});
