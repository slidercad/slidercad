import { describe, expect, it } from 'vitest';
import {
	addReadOnlyChange,
	movablePaths,
	moveTarget,
	noticeMessage,
	removeReadOnlyNotice,
	unlockWarning,
} from './readOnlyNotices';
import type { Library, ReadOnlyChangedFile, ReadOnlyLibraryChange } from './types';

function change(files: ReadOnlyChangedFile[], overrides: Partial<ReadOnlyLibraryChange> = {}): ReadOnlyLibraryChange {
	return { library_id: 'models', library_name: 'SliderCAD Models', files, total: files.length, ...overrides };
}
const added = (path: string): ReadOnlyChangedFile => ({ path, change: 'added' });
const modified = (path: string): ReadOnlyChangedFile => ({ path, change: 'modified' });

const mine: Library = { id: 'mine', name: 'My Models', path: '/mine' };
const locked: Library = { id: 'models', name: 'SliderCAD Models', path: '/models', read_only: true };

describe('addReadOnlyChange', () => {
	it('shows one notice per library', () => {
		let notices = addReadOnlyChange([], new Set(), change([added('a.py')]));
		notices = addReadOnlyChange(notices, new Set(), change([added('b.py')], { library_id: 'other' }));
		expect(notices.map((n) => n.library_id)).toEqual(['models', 'other']);
	});

	it('folds a later event for the same library into its notice', () => {
		let notices = addReadOnlyChange([], new Set(), change([added('a.py'), modified('lib.py')]));
		notices = addReadOnlyChange(notices, new Set(), change([added('b.py'), modified('a.py'), added('lib.py')]));
		expect(notices).toHaveLength(1);
		// a.py stays added although it was edited afterwards; lib.py is the later change.
		expect(notices[0].files).toEqual([added('a.py'), added('b.py'), added('lib.py')]);
		expect(notices[0].total).toBe(3);
	});

	it('counts files past the server cap', () => {
		const first = change([added('a.py')], { total: 80 });
		const notices = addReadOnlyChange([first], new Set(), change([added('b.py')], { total: 1 }));
		expect(notices[0].total).toBe(2 + 79);
	});

	it('stays quiet for a library the user already dealt with', () => {
		expect(addReadOnlyChange([], new Set(['models']), change([added('a.py')]))).toEqual([]);
	});

	it('ignores an event that lists nothing', () => {
		expect(addReadOnlyChange([], new Set(), change([]))).toEqual([]);
	});
});

describe('removeReadOnlyNotice', () => {
	it('drops only that library', () => {
		const notices = [change([added('a.py')]), change([added('b.py')], { library_id: 'other' })];
		expect(removeReadOnlyNotice(notices, 'models').map((n) => n.library_id)).toEqual(['other']);
	});
});

describe('movablePaths and moveTarget', () => {
	it('moves only added Python files', () => {
		expect(movablePaths(change([added('a.py'), modified('b.py'), added('presets.json')]))).toEqual(['a.py']);
	});

	it('moves to the first writable library, if any', () => {
		expect(moveTarget([locked, mine])).toBe(mine);
		expect(moveTarget([locked])).toBeNull();
	});
});

describe('noticeMessage', () => {
	it('names one added file and offers to move it', () => {
		expect(noticeMessage(change([added('clip.py')]), mine)).toBe(
			'clip.py was added to SliderCAD Models, which is read-only and replaced when it updates. Move it to My Models?',
		);
	});

	it('lists a few added files and says them', () => {
		expect(noticeMessage(change([added('a.py'), added('b.py'), added('c.py')]), mine)).toBe(
			'a.py, b.py and c.py were added to SliderCAD Models, which is read-only and replaced when it updates. Move them to My Models?',
		);
	});

	it('counts many added files', () => {
		const files = ['a', 'b', 'c', 'd'].map((n) => added(`${n}.py`));
		expect(noticeMessage(change(files), mine)).toContain('4 files were added to SliderCAD Models');
		expect(noticeMessage(change(files.slice(0, 1), { total: 60 }), mine)).toContain('60 files were added');
	});

	it('leaves the question out when there is no writable library', () => {
		expect(noticeMessage(change([added('clip.py')]), null)).toBe(
			'clip.py was added to SliderCAD Models, which is read-only and replaced when it updates.',
		);
	});

	it('says an edit will be lost rather than offering to move it', () => {
		expect(noticeMessage(change([modified('box/box.py')]), mine)).toBe(
			'box/box.py was changed in SliderCAD Models, which is read-only and replaced when it updates, so that change will be lost.',
		);
		expect(noticeMessage(change([modified('a.py'), modified('b.py')]), mine)).toContain(
			'so those changes will be lost',
		);
	});

	it('asks only about the new files when some were edited', () => {
		expect(noticeMessage(change([added('new.py'), modified('old.py')]), mine)).toBe(
			'2 files were added or changed in SliderCAD Models, which is read-only and replaced when it updates. Move the new file to My Models?',
		);
		expect(noticeMessage(change([modified('old.py'), modified('older.py'), added('x.txt')]), mine)).not.toContain(
			'Move',
		);
	});
});

describe('unlockWarning', () => {
	it('says updates overwrite local changes', () => {
		expect(unlockWarning('SliderCAD Models')).toBe(
			'Unlock SliderCAD Models? When it updates, the update will overwrite any changes made there.',
		);
	});
});
