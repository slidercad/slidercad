import { describe, expect, it } from 'vitest';
import {
	hasLibraryFromSource,
	isMissingRequirement,
	libraryBadges,
	libraryRowAction,
	librarySourceIcon,
	requirementAction,
	requirementLabel,
} from './libraryStatus';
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
		expect(libraryRowAction(status({ adoptable: true, source: 'github.com/o/r' }))).toBe('check');
		expect(libraryRowAction(status({ adoptable: true, source: 'github.com/o/r', latest_commit: sha2 }))).toBe(
			'update',
		);
		expect(libraryRowAction(status({ is_git_repo: true, adoptable: true }))).toBeNull();
		expect(libraryRowAction(undefined)).toBeNull();
	});
});

describe('libraryBadges', () => {
	it('flags updates and edits, but not edits inside a git checkout', () => {
		expect(libraryBadges(undefined)).toEqual({ updateAvailable: false, modified: false });
		expect(libraryBadges(status({ updatable: true, update_available: true, locally_modified: true }))).toEqual({
			updateAvailable: true,
			modified: true,
		});
		expect(libraryBadges(status({ is_git_repo: true, locally_modified: true })).modified).toBe(false);
	});
});

describe('requirementAction', () => {
	const fromGitHub = { alias: 'models', id: 'slidercad_models', source: 'github.com/slidercad/models' };

	it('adds a copy already downloaded before offering a download', () => {
		expect(requirementAction({ ...fromGitHub, existing_path: '/w/slidercad-models' }, true)).toBe('add-folder');
		expect(requirementAction(fromGitHub, true)).toBe('install');
	});

	it('points to Manage Libraries when there is nothing to fetch, or no desktop app', () => {
		expect(requirementAction({ alias: 'h', id: 'helpers', source: '' }, true)).toBe('manage');
		expect(requirementAction(fromGitHub, false)).toBe('manage');
	});

	it('names a requirement by its source, then its id', () => {
		expect(requirementLabel(fromGitHub)).toBe('github.com/slidercad/models');
		expect(requirementLabel({ alias: 'h', id: 'helpers', source: '' })).toBe('helpers');
	});
});

describe('isMissingRequirement', () => {
	it('finds a source some library requires and lacks', () => {
		const statuses = {
			mine: status({
				id: 'mine',
				missing_requires: [{ alias: 'm', id: 'slidercad_models', source: 'github.com/slidercad/models' }],
			}),
		};
		expect(isMissingRequirement(statuses, 'github.com/slidercad/models')).toBe(true);
		expect(isMissingRequirement(statuses, 'github.com/someone/else')).toBe(false);
	});
});

describe('hasLibraryFromSource', () => {
	it('matches a configured library by source', () => {
		const statuses = { models: status({ source: 'github.com/slidercad/models' }) };
		expect(hasLibraryFromSource(statuses, 'github.com/slidercad/models')).toBe(true);
		expect(hasLibraryFromSource(statuses, 'github.com/someone/else')).toBe(false);
	});
});
