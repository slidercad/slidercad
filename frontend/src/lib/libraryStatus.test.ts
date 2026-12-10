import { describe, expect, it } from 'vitest';
import { libraryBadges, libraryRowAction, librarySourceIcon, shortCommit } from './libraryStatus';
import type { LibraryStatus } from './types';

const sha2 = '2'.repeat(40);

function status(overrides: Partial<LibraryStatus>): LibraryStatus {
	return {
		id: 'models',
		is_git_repo: false,
		updatable: false,
		adoptable: false,
		update_available: false,
		locally_modified: false,
		missing_requires: [],
		...overrides,
	};
}

describe('librarySourceIcon', () => {
	it('marks git checkouts with where they track', () => {
		expect(
			librarySourceIcon(
				status({ is_git_repo: true, git_remote: 'github.com/o/r', git_branch: 'main', source: 'x' }),
			),
		).toEqual({
			kind: 'git',
			title: 'Git checkout of github.com/o/r (main). Update it with git.',
			updateAvailable: false,
		});
		expect(librarySourceIcon(status({ is_git_repo: true }))?.title).toBe('Git checkout. Update it with git.');
	});

	it('marks downloaded libraries with a cloud, flagging updates', () => {
		expect(librarySourceIcon(status({ updatable: true, source: 'github.com/o/r' }))).toEqual({
			kind: 'cloud',
			title: 'Downloaded from github.com/o/r.',
			updateAvailable: false,
		});
		const withUpdate = librarySourceIcon(
			status({ updatable: true, update_available: true, source: 'github.com/o/r' }),
		);
		expect(withUpdate?.updateAvailable).toBe(true);
		expect(withUpdate?.title).toContain('update is available');
		expect(librarySourceIcon(status({ adoptable: true, source: 'github.com/o/r' }))?.kind).toBe('cloud');
	});

	it('shows nothing for a plain folder', () => {
		expect(librarySourceIcon(undefined)).toBeNull();
		expect(librarySourceIcon(status({ source: 'github.com/o/r' }))).toBeNull();
	});
});

describe('libraryRowAction', () => {
	it('offers a line only when there is something to do', () => {
		expect(libraryRowAction(status({ updatable: true, update_available: true, latest_commit: sha2 }))).toBe(
			'update',
		);
		expect(libraryRowAction(status({ updatable: true, latest_commit: sha2 }))).toBeNull();
		const installed = { source: 'github.com/o/r', commit: '1'.repeat(40) };
		expect(libraryRowAction(status({ updatable: true, locally_modified: true, origin: installed }))).toBe(
			'restore',
		);
		// A newer version takes precedence: updating also replaces the edits.
		expect(
			libraryRowAction(
				status({
					updatable: true,
					locally_modified: true,
					origin: installed,
					update_available: true,
					latest_commit: sha2,
				}),
			),
		).toBe('update');
		expect(libraryRowAction(status({ adoptable: true, source: 'github.com/o/r' }))).toBe('track');
		expect(libraryRowAction(status({ is_git_repo: true, adoptable: true }))).toBeNull();
		expect(libraryRowAction(undefined)).toBeNull();
		expect(shortCommit(sha2)).toBe('2222222');
	});
});

describe('libraryBadges', () => {
	it('flags updates and edits, but not edits inside a git checkout', () => {
		expect(libraryBadges(undefined)).toEqual({ updateAvailable: false, edited: false });
		expect(libraryBadges(status({ updatable: true, update_available: true, locally_modified: true }))).toEqual({
			updateAvailable: true,
			edited: true,
		});
		expect(libraryBadges(status({ is_git_repo: true, locally_modified: true })).edited).toBe(false);
	});
});
