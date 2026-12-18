import { execFileSync, execSync } from 'node:child_process';
import { frontendDir, repoDir, serverPath } from './paths';

/** Builds the frontend and the server before any test, so a run never tests an old build. */
export default function build(): void {
	execSync('npm run build', { cwd: frontendDir, stdio: 'pipe' });
	execFileSync('go', ['build', '-tags', 'server', '-o', serverPath, '.'], { cwd: repoDir, stdio: 'pipe' });
}
