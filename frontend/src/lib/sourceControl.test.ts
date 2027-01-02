import { describe, expect, it } from 'vitest';
import {
	actionNotice,
	commitWarnings,
	discardOutcome,
	formatLastFetched,
	formatRelativeTime,
	groupGitChanges,
	modelGitBadge,
	parseUnifiedDiff,
	statusBarSummary,
	statusMeta,
} from './sourceControl';
import { makeGitChange as change, makeGitStatus, makeModel } from './testing/studio';

const flat = (id: string, rel_path: string) => makeModel(id, { rel_path });

describe('groupGitChanges', () => {
	const box = makeModel('lib/box', { name: 'Box' });
	const paths = (files: string[], models = [box]) =>
		groupGitChanges(
			files.map((path) => change(path)),
			models,
			'lib',
		).map(({ label, changes }) => [label, ...changes.map(({ path }) => path)]);

	it('gives a model everything in a folder of its own', () => {
		const files = ['box/box.py', 'box/presets.json', 'box/images/front.png'];
		expect(paths(files)).toEqual([['Box', ...files]]);
	});

	it('gives models that share a folder only their own file and presets', () => {
		const models = [flat('lib/parts/bolt', 'parts/bolt.py'), flat('lib/parts/nut', 'parts/nut.py')];
		expect(paths(['parts/nut.presets.json', 'parts/bolt.py', 'parts/README.md'], models)).toEqual([
			['parts/bolt', 'parts/bolt.py'],
			['parts/nut', 'parts/nut.presets.json'],
			['Library & other files', 'parts/README.md'],
		]);
		// Also when the folder has the name of one of them.
		const beside = [box, flat('lib/lid', 'box/lid.py')];
		expect(paths(['box/README.md'], beside)).toEqual([['Library & other files', 'box/README.md']]);
	});

	it('takes the presets beside a model at the root, but nothing else there', () => {
		const models = [flat('lib/cup', 'cup.py')];
		expect(paths(['library.json', 'cup.presets.json'], models)).toEqual([
			['cup', 'cup.presets.json'],
			['Library & other files', 'library.json'],
		]);
	});

	it('gives a model inside the folder of another its own files', () => {
		const lid = flat('lib/box/lid', 'box/lid/lid.py');
		expect(paths(['box/README.md', 'box/lid/README.md'], [box, lid])).toEqual([
			['Box', 'box/README.md'],
			['box/lid', 'box/lid/README.md'],
		]);
	});

	it('sorts by name, and leaves deleted models and those of other libraries to the rest', () => {
		const models = [box, makeModel('lib/arm', { name: 'Arm' }), makeModel('other/gone')];
		expect(paths(['gone/gone.py', 'box/box.py', 'arm/arm.py'], models)).toEqual([
			['Arm', 'arm/arm.py'],
			['Box', 'box/box.py'],
			['Library & other files', 'gone/gone.py'],
		]);
	});

	it('puts the old path of a moved file with the model that it is part of now', () => {
		const moved = (path: string, moved_from: string) => ({ ...change(path, 'untracked'), moved_from });
		const changes = [
			change('crate/crate.py', 'deleted'),
			change('crate/presets.json', 'deleted'),
			change('gone.py', 'deleted'),
			change('box/notes.md', 'deleted'),
			moved('box/box.py', 'crate/crate.py'),
			moved('box/presets.json', 'crate/presets.json'),
			moved('docs/notes.md', 'box/notes.md'),
		];
		const [group, others] = groupGitChanges(changes, [box], 'lib');
		expect(group.changes.map(({ path }) => path)).toEqual([
			'crate/crate.py',
			'crate/presets.json',
			'box/notes.md',
			'box/box.py',
			'box/presets.json',
		]);
		expect(others.changes.map(({ path }) => path)).toEqual(['gone.py', 'docs/notes.md']);
		expect(modelGitBadge(box, group.changes)).toBe('modified');
	});
});

describe('modelGitBadge', () => {
	const box = makeModel('lib/box');

	it('is absent without changes', () => {
		expect(modelGitBadge(box, [])).toBeNull();
	});

	it('is new only when git has nothing of the model', () => {
		const py = change('box/box.py', 'untracked');
		expect(modelGitBadge(box, [py, change('box/presets.json', 'added')])).toBe('new');
		expect(modelGitBadge(box, [py, change('box/presets.json')])).toBe('modified');
		expect(modelGitBadge(box, [change('box/README.md', 'untracked')])).toBe('modified');
		expect(modelGitBadge(box, [change('box/README.md', 'deleted')])).toBe('modified');
	});
});

describe('commitWarnings', () => {
	const broken = makeModel('lib/bad', { name: 'Bad', parse_error: 'SyntaxError' });
	const box = makeModel('lib/box', { name: 'Box' });
	const warnings = (parts: Partial<Parameters<typeof commitWarnings>[0]> = {}) =>
		commitWarnings({
			changes: [change('bad/bad.py'), change('box/presets.json')],
			selectedPaths: ['bad/bad.py', 'box/presets.json'],
			models: [broken, box, makeModel('other/cup', { name: 'Cup' })],
			libraryId: 'lib',
			activeModelId: 'lib/box',
			activeModelFailed: false,
			unsavedModelIds: new Set(),
			...parts,
		});

	it('names the models to commit that do not load or build', () => {
		expect(warnings().failingModels).toEqual(['Bad']);
		expect(warnings({ activeModelFailed: true }).failingModels).toEqual(['Bad', 'Box']);
		expect(warnings({ activeModelFailed: true, selectedPaths: ['bad/bad.py'] }).failingModels).toEqual(['Bad']);
	});

	it('names the models of the library with unsaved values', () => {
		expect(warnings({ unsavedModelIds: new Set(['lib/box', 'other/cup']) }).unsavedModels).toEqual(['Box']);
	});

	it('says nothing while nothing would be committed', () => {
		const none = warnings({ selectedPaths: [], unsavedModelIds: new Set(['lib/box']) });
		expect(none).toEqual({ failingModels: [], unsavedModels: [] });
	});
});

describe('discardOutcome', () => {
	it('says which files go back to the last commit and which to the trash', () => {
		const outcome = discardOutcome([
			change('box/box.py'),
			change('box/gone.py', 'deleted'),
			change('box/new.py', 'untracked'),
			change('box/added.py', 'added'),
			{ ...change('box/lid.py', 'renamed'), orig_path: 'box/top.py' },
			{ ...change('box/brief.py', 'deleted'), orig_path: 'box/long.py' },
			change('box.py', 'deleted'),
			{ ...change('box/cup.py', 'untracked'), moved_from: 'box.py' },
		]);
		expect(outcome.restored).toEqual([
			{ path: 'box/box.py' },
			{ path: 'box/gone.py' },
			{ path: 'box/top.py', note: 'renamed to box/lid.py' },
			{ path: 'box/long.py', note: 'renamed to box/brief.py' },
			{ path: 'box.py', note: 'renamed to box/cup.py' },
		]);
		expect(outcome.trashed).toEqual([
			{ path: 'box/new.py' },
			{ path: 'box/added.py' },
			{ path: 'box/lid.py', note: 'renamed from box/top.py' },
			{ path: 'box/cup.py', note: 'renamed from box.py' },
		]);
	});
});

describe('parseUnifiedDiff', () => {
	it('numbers the lines of each hunk', () => {
		const diff = [
			'--- a/box.py',
			'+++ b/box.py',
			'@@ -1,3 +1,3 @@ def create():',
			' a',
			'--- not a header',
			'+++ nor this',
			' c',
			'@@ -10 +10,2 @@',
			'-x',
			'+x',
			'+y',
			'\\ No newline at end of file',
			'',
		].join('\n');
		expect(parseUnifiedDiff(diff).map(({ kind, oldLine, newLine }) => [kind, oldLine, newLine])).toEqual([
			['meta', undefined, undefined],
			['meta', undefined, undefined],
			['hunk', undefined, undefined],
			['context', 1, 1],
			['del', 2, undefined],
			['add', undefined, 2],
			['context', 3, 3],
			['hunk', undefined, undefined],
			['del', 10, undefined],
			['add', undefined, 10],
			['add', undefined, 11],
			['meta', undefined, undefined],
		]);
	});

	it('is empty for no diff', () => {
		expect(parseUnifiedDiff('')).toEqual([]);
	});
});

describe('formatRelativeTime', () => {
	const now = Date.parse('2026-06-30T12:00:00Z');

	it.each([
		['2026-06-30T12:00:20Z', 'just now'],
		['2026-06-30T11:55:00Z', '5m ago'],
		['2026-06-30T09:30:00Z', '2h ago'],
		['2026-06-27T12:00:00Z', '3d ago'],
		['2020-01-01T12:00:00Z', new Date('2020-01-01T12:00:00Z').toLocaleDateString()],
		['nonsense', ''],
	])('%s is %s', (iso, text) => {
		expect(formatRelativeTime(iso, now)).toBe(text);
	});

	it('says when the remote was last asked, or that it was not', () => {
		expect(formatLastFetched('2026-06-30T11:56:00Z', now)).toBe('Last fetched 4m ago');
		expect(formatLastFetched(undefined, now)).toBe('Not fetched yet');
	});
});

describe('statusBarSummary', () => {
	it('is absent outside a repository', () => {
		expect(statusBarSummary(undefined)).toBeNull();
		expect(statusBarSummary(makeGitStatus({ is_git_repo: false }))).toBeNull();
	});

	it('sums up the branch', () => {
		expect(statusBarSummary(makeGitStatus())?.title).toBe(
			'Branch main, no uncommitted changes. Open Source Control',
		);
		const busy = makeGitStatus({ changes: [change('a'), change('b')], ahead: 1, behind: 3 });
		expect(statusBarSummary(busy)).toEqual({
			branch: 'main',
			changed: 2,
			ahead: 1,
			behind: 3,
			problem: false,
			title: 'Branch main, 2 uncommitted changes, 1 commit to push, 3 commits to pull. Open Source Control',
		});
	});

	it('does not call a repository clean that git could not read', () => {
		const missing = statusBarSummary(makeGitStatus({ git_available: false }));
		expect(missing).toMatchObject({ problem: true, title: 'Branch main, git was not found. Open Source Control' });
		expect(statusBarSummary(makeGitStatus({ error: 'dubious ownership' }))?.title).toContain('could not read');
	});
});

it('gives every file status a letter', () => {
	const statuses = ['modified', 'added', 'deleted', 'renamed', 'untracked', 'conflicted'] as const;
	expect(statuses.map((status) => statusMeta(status).letter).join('')).toBe('MADRU!');
});

it('confirms what an action did', () => {
	expect(actionNotice('commit', '', { committed: 1 })).toBe('Committed 1 file.');
	expect(actionNotice('pull', 'Already up to date.')).toBe('Already up to date.');
	expect(actionNotice('pull', 'Updating 1..2')).toBe('Pulled.');
	expect(actionNotice('push', 'Everything up-to-date')).toBe('Nothing to push.');
});
