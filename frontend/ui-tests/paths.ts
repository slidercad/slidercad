import { existsSync } from 'node:fs';
import { homedir } from 'node:os';
import path from 'node:path';

export const frontendDir = path.resolve(import.meta.dirname, '..');
export const repoDir = path.resolve(frontendDir, '..');
export const demoLibraryDir = path.join(repoDir, 'examples', 'demo_library');
export const serverPath = path.join(
	repoDir,
	'bin',
	process.platform === 'win32' ? 'slidercad-ui-tests.exe' : 'slidercad-ui-tests',
);

/** A Python with build123d: E2E_PYTHON_PATH, the repository's .venv, or the one SliderCAD set up. */
export function findPython(): string {
	const fromEnv = process.env.E2E_PYTHON_PATH;
	if (fromEnv) return fromEnv;
	const home = homedir();
	const candidates = [
		path.join(repoDir, '.venv', 'bin', 'python'),
		path.join(repoDir, '.venv', 'Scripts', 'python.exe'),
		path.join(home, '.local', 'share', 'slidercad', 'venv', 'bin', 'python'),
		path.join(home, 'Library', 'Caches', 'slidercad', 'venv', 'bin', 'python'),
		path.join(home, 'AppData', 'Local', 'slidercad', 'venv', 'Scripts', 'python.exe'),
	];
	const found = candidates.find((candidate) => existsSync(candidate));
	if (!found) throw new Error('No Python with build123d found. Set E2E_PYTHON_PATH to one.');
	return found;
}
