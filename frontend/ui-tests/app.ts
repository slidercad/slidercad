import { expect, test as base, type Locator, type Page } from '@playwright/test';
import { spawn, type ChildProcess } from 'node:child_process';
import { cpSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createServer, type AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { demoLibraryDir, findPython, serverPath } from './paths';

/** The config.json a test starts with, over the defaults in startingConfig(). */
type Settings = Record<string, unknown>;

/** SliderCAD open in a browser page, with the parts of it most tests need found by name. */
class App {
	constructor(
		readonly page: Page,
		/** This test's own copy of the demo library. Tests may change it. */
		readonly libraryDir: string,
	) {}

	/** The strip with an icon for every pane. */
	get dock(): Locator {
		return this.page.getByRole('toolbar', { name: 'Panes' });
	}

	get explorer(): Locator {
		return this.page.locator('#models-pane');
	}

	get parameters(): Locator {
		return this.page.locator('#model-workspace');
	}

	get menu(): Locator {
		return this.page.getByRole('menu');
	}

	/** A model, component or spec's whole row in the Explorer, by the name shown on it. */
	row(name: string): Locator {
		return this.explorer.locator('.nav-tree__row').filter({ has: this.page.getByText(name, { exact: true }) });
	}

	/** Picks an entry of the title bar's layout menu. */
	async pickFromLayoutMenu(name: string): Promise<void> {
		await this.page.getByRole('button', { name: 'Layout view' }).click();
		// Dialogs stay in the page when they are closed, and one of them lists the layouts too.
		await this.page.getByText(name, { exact: true }).filter({ visible: true }).click();
	}

	/** Opens a model and waits until it is drawn. */
	async open(name: string): Promise<void> {
		await this.row(name).click();
		await expect(this.page.getByRole('button', { name: 'Export model' })).toBeEnabled({ timeout: 45_000 });
	}
}

interface Fixtures {
	/** Set with test.use({ settings: { theme: 'slider-dark' } }). */
	settings: Settings;
	app: App;
}

/**
 * Every test gets its own server, settings folder, library copy and browser profile, all deleted
 * afterwards, so nothing one test changes can reach another or the developer's own SliderCAD.
 */
export const test = base.extend<Fixtures>({
	settings: [{}, { option: true }],

	app: async ({ page, settings }, use) => {
		const dir = mkdtempSync(path.join(tmpdir(), 'slidercad-ui-'));
		const libraryDir = path.join(dir, 'demo_library');
		cpSync(demoLibraryDir, libraryDir, { recursive: true });
		const env = isolatedEnv(dir);
		writeConfig(env, { ...startingConfig(dir, libraryDir), ...settings });

		const port = await freePort();
		const server = spawn(serverPath, { env: { ...env, WAILS_SERVER_PORT: String(port) }, cwd: dir });
		let log = '';
		server.stdout.on('data', (data) => (log += data));
		server.stderr.on('data', (data) => (log += data));
		try {
			const url = `http://localhost:${port}/`;
			await waitForServer(url, server, () => log);
			await page.goto(url);
			const app = new App(page, libraryDir);
			await expect(app.row('Gridfinity Bin')).toBeVisible({ timeout: 30_000 });
			await use(app);
		} finally {
			await stop(server);
			rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
		}
	},
});

export { expect };

function startingConfig(dir: string, libraryDir: string): Settings {
	return {
		libraries: [{ id: 'demo', name: 'Demo Library', path: libraryDir }],
		python_path: findPython(),
		export_dir: path.join(dir, 'exports'),
		theme: 'slider-gray',
		onboarding_completed: true,
		check_for_updates: false,
	};
}

/** The environment with every folder SliderCAD could read or write pointed inside dir. */
function isolatedEnv(dir: string): NodeJS.ProcessEnv {
	return {
		...process.env,
		HOME: path.join(dir, 'home'),
		USERPROFILE: path.join(dir, 'home'),
		APPDATA: path.join(dir, 'config'),
		XDG_CONFIG_HOME: path.join(dir, 'config'),
		LOCALAPPDATA: path.join(dir, 'data'),
		XDG_DATA_HOME: path.join(dir, 'data'),
		XDG_CACHE_HOME: path.join(dir, 'cache'),
	};
}

function writeConfig(env: NodeJS.ProcessEnv, config: Settings): void {
	// Where Go's os.UserConfigDir looks.
	const root =
		process.platform === 'darwin' ? path.join(env.HOME!, 'Library', 'Application Support') : env.XDG_CONFIG_HOME!;
	mkdirSync(path.join(root, 'slidercad'), { recursive: true });
	writeFileSync(path.join(root, 'slidercad', 'config.json'), JSON.stringify(config, null, 2));
}

function freePort(): Promise<number> {
	return new Promise((resolve, reject) => {
		const probe = createServer();
		probe.once('error', reject);
		probe.listen(0, '127.0.0.1', () => {
			const { port } = probe.address() as AddressInfo;
			probe.close(() => resolve(port));
		});
	});
}

async function waitForServer(url: string, server: ChildProcess, log: () => string): Promise<void> {
	const deadline = Date.now() + 20_000;
	while (Date.now() < deadline) {
		if (server.exitCode !== null) break;
		try {
			if ((await fetch(url)).ok) return;
		} catch {
			// Not listening yet.
		}
		await new Promise((resolve) => setTimeout(resolve, 100));
	}
	throw new Error(`The server did not start.\n${log()}`);
}

async function stop(server: ChildProcess): Promise<void> {
	if (server.exitCode !== null) return;
	const exited = new Promise((resolve) => server.once('exit', resolve));
	server.kill();
	await exited;
}
