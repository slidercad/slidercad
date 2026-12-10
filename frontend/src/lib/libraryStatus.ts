import type { LibraryStatus } from './types';

/** The 7-character form GitHub shows. */
export function shortCommit(sha: string | undefined): string {
	return (sha ?? '').slice(0, 7);
}

/** The icon beside a library's padlock saying where it comes from. */
export interface LibrarySourceIcon {
	kind: 'git' | 'cloud';
	/** Hover text. */
	title: string;
	updateAvailable: boolean;
}

/**
 * A git checkout gets the branch icon (it is updated with git, never by
 * SliderCAD); a library downloaded from GitHub gets the cloud. Anything else,
 * including a folder whose library.json merely names a source, gets none.
 */
export function librarySourceIcon(status: LibraryStatus | undefined): LibrarySourceIcon | null {
	if (!status) return null;
	if (status.is_git_repo) {
		const where = status.git_remote ? ` of ${status.git_remote}` : '';
		const branch = status.git_branch ? ` (${status.git_branch})` : '';
		return { kind: 'git', title: `Git checkout${where}${branch}. Update it with git.`, updateAvailable: false };
	}
	const source = status.source ?? 'GitHub';
	if (status.updatable) {
		return {
			kind: 'cloud',
			title: status.update_available
				? `Downloaded from ${source}. An update is available in Manage Libraries.`
				: `Downloaded from ${source}.`,
			updateAvailable: status.update_available,
		};
	}
	if (status.adoptable) {
		return {
			kind: 'cloud',
			title: `From ${source}. Use Check for updates in Manage Libraries to track its updates.`,
			updateAvailable: false,
		};
	}
	return null;
}

/** What the line under a Manage Libraries row offers, if anything. */
export type LibraryRowAction = 'update' | 'track' | null;

export function libraryRowAction(status: LibraryStatus | undefined): LibraryRowAction {
	if (!status || status.is_git_repo) return null;
	if (status.updatable && status.update_available && status.latest_commit) return 'update';
	if (status.adoptable) return 'track';
	return null;
}
