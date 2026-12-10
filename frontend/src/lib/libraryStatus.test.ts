import { describe, expect, it } from 'vitest';
import { libraryUpdateState, librarySourceLine, shortCommit } from './libraryStatus';
import type { LibraryStatus } from './types';

const sha1 = '1'.repeat(40);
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

describe('libraryUpdateState', () => {
	it('covers each row state', () => {
		expect(libraryUpdateState(undefined)).toBe('none');
		expect(libraryUpdateState(status({ is_git_repo: true, source: 'github.com/o/r' }))).toBe('git');
		expect(libraryUpdateState(status({ updatable: true, update_available: true, latest_commit: sha2 }))).toBe(
			'update-available',
		);
		expect(libraryUpdateState(status({ updatable: true, latest_commit: sha1 }))).toBe('up-to-date');
		expect(libraryUpdateState(status({ updatable: true }))).toBe('not-checked');
		expect(libraryUpdateState(status({ adoptable: true, source: 'github.com/o/r' }))).toBe('untracked');
		expect(libraryUpdateState(status({}))).toBe('none');
	});
});

describe('librarySourceLine', () => {
	it('shows the source and the installed commit', () => {
		expect(librarySourceLine(status({}))).toBe('');
		expect(librarySourceLine(status({ source: 'github.com/o/r' }))).toBe('github.com/o/r');
		expect(
			librarySourceLine(status({ source: 'github.com/o/r', origin: { source: 'github.com/o/r', commit: sha1 } })),
		).toBe('github.com/o/r · 1111111');
		expect(shortCommit(undefined)).toBe('');
	});
});
