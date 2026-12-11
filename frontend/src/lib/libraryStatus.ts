import type { LibraryMissingRequirement, LibraryStatus } from './types';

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
			title: `From ${source}. Check for updates in Manage Libraries.`,
			updateAvailable: false,
		};
	}
	return null;
}

/**
 * What the line under a Manage Libraries row offers, if anything: an update to
 * the latest version, restoring the installed version over local edits, or a
 * check for updates of a library SliderCAD did not download itself.
 */
export type LibraryRowAction = 'update' | 'restore' | 'check' | null;

export function libraryRowAction(status: LibraryStatus | undefined): LibraryRowAction {
	if (!status || status.is_git_repo) return null;
	if (status.updatable && status.update_available && status.latest_commit) return 'update';
	if (status.updatable && status.locally_modified && status.origin?.commit) return 'restore';
	// SliderCAD did not download this folder, so it cannot know whether it is
	// current until a check has found the latest version to compare it with.
	if (status.adoptable) return status.latest_commit ? 'update' : 'check';
	return null;
}

/** The badges beside a library's count: an available update, and edits to a downloaded library. */
export function libraryBadges(status: LibraryStatus | undefined): { updateAvailable: boolean; edited: boolean } {
	return {
		updateAvailable: Boolean(status?.updatable && status.update_available),
		edited: Boolean(status?.locally_modified && !status.is_git_repo),
	};
}

/**
 * What a missing `requires` entry offers: add the copy already downloaded into
 * SliderCAD's workspace, install it from GitHub, or (with no source to fetch
 * from) only a pointer to Manage Libraries. Installing needs the desktop app.
 */
export type RequirementAction = 'add-folder' | 'install' | 'manage';

export function requirementAction(req: LibraryMissingRequirement, hasDesktop: boolean): RequirementAction {
	if (!hasDesktop) return 'manage';
	if (req.existing_path) return 'add-folder';
	return req.source ? 'install' : 'manage';
}

/** How a requirement is named to the user: its source when it has one, else its id. */
export function requirementLabel(req: LibraryMissingRequirement): string {
	return req.source || req.id || req.alias;
}

/** Whether some configured library requires the given source and does not have it. */
export function isMissingRequirement(statuses: Record<string, LibraryStatus>, source: string): boolean {
	return Object.values(statuses).some((st) => st.missing_requires.some((req) => req.source === source));
}

/** Whether any configured library was downloaded from, or declares, the given source. */
export function hasLibraryFromSource(statuses: Record<string, LibraryStatus>, source: string): boolean {
	return Object.values(statuses).some((st) => st.source === source);
}
