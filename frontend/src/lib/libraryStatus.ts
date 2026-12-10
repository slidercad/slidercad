import type { LibraryStatus } from './types';

/** The 7-character form GitHub shows. */
export function shortCommit(sha: string | undefined): string {
	return (sha ?? '').slice(0, 7);
}

/** Which update state a Manage Libraries row shows. */
export type LibraryUpdateState = 'git' | 'update-available' | 'up-to-date' | 'not-checked' | 'untracked' | 'none';

export function libraryUpdateState(status: LibraryStatus | undefined): LibraryUpdateState {
	if (!status) return 'none';
	if (status.is_git_repo) return 'git';
	if (status.updatable) {
		if (status.update_available) return 'update-available';
		return status.latest_commit ? 'up-to-date' : 'not-checked';
	}
	if (status.adoptable) return 'untracked';
	return 'none';
}

/** Source line under a library row: "github.com/owner/repo · abc1234". */
export function librarySourceLine(status: LibraryStatus | undefined): string {
	if (!status?.source) return '';
	const commit = shortCommit(status.origin?.commit);
	return commit ? `${status.source} · ${commit}` : status.source;
}
