import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { GitLibraryStatus } from '../lib/types';

vi.hoisted(() => {
	// Only the desktop app's window has this pane, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
});
vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { comparison } from '../lib/comparisonState.svelte';
import { sourceControl } from '../lib/sourceControlState.svelte';
import { studio } from '../lib/studioState.svelte';
import { makeGitChange, makeGitStatus, makeModel, mockApi, supportDialogs } from '../lib/testing/studio';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import DiscardChangesModal from './DiscardChangesModal.svelte';
import GitDiffModal from './GitDiffModal.svelte';
import SourceControlPane from './SourceControlPane.svelte';

const commit = (short_sha: string, unpushed: boolean) => ({
	sha: short_sha.repeat(5),
	short_sha,
	subject: `Change ${short_sha}`,
	author: 'Ada',
	date: new Date().toISOString(),
	unpushed,
});

describe('SourceControlPane', () => {
	let mounted: Record<string, unknown>[] = [];
	const pane = () => document.querySelector('#source-control-pane')!;
	const text = () => pane().textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...pane().querySelectorAll('button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		);
	const settle = async () => {
		await new Promise((resolve) => setTimeout(resolve));
		flushSync();
	};

	async function open(status: Partial<GitLibraryStatus> = {}, others: GitLibraryStatus[] = []): Promise<void> {
		const lib = makeGitStatus(status);
		mockApi.getGitOverview.mockResolvedValue({ libraries: lib.is_git_repo ? [lib, ...others] : others });
		mockApi.getLibraryGitStatus.mockResolvedValue(lib);
		await sourceControl.refreshOverview();
		mounted = [SourceControlPane, GitDiffModal, DiscardChangesModal].map((component) =>
			mount(component, { target: document.body }),
		);
		flushSync();
		await settle();
	}

	beforeEach(() => {
		supportDialogs();
		vi.resetAllMocks();
		studio.hasDesktop = true;
		studio.models = [makeModel('lib/box', { name: 'Box' })];
		studio.activeModel = studio.models[0];
		workspaceLayout.show('git');
	});

	afterEach(async () => {
		for (const each of mounted) await unmount(each);
		mounted = [];
		document.body.innerHTML = '';
		sourceControl.closeDiff();
		sourceControl.discardTarget = null;
		sourceControl.actionError = null;
		sourceControl.linkError = '';
		sourceControl.commitMessage = '';
		sourceControl.selectedLibraryId = '';
	});

	it('shows the branch, how far it is from the remote, and the commits not pushed yet', async () => {
		await open({
			ahead: 2,
			behind: 1,
			last_fetched_at: new Date(Date.now() - 4 * 60_000).toISOString(),
			commits: [commit('abc1234', true), commit('def5678', false)],
		});
		expect(pane().querySelector('.source-control__branch')!.textContent).toBe('main');
		expect(pane().querySelector('[title*="tracks origin/main"]')).not.toBeNull();
		expect(text()).toContain('Last fetched 4m ago');
		expect(button('Push (2)')).toBeDefined();
		expect(button('Pull (1)')).toBeDefined();
		expect(text()).toContain('Working tree clean');
		expect(pane().querySelector('form')).toBeNull();
		const commits = [...pane().querySelectorAll('li.source-control__commit')].map((row) => row.textContent);
		expect(commits.map((row) => row!.includes('Unpushed'))).toEqual([true, false]);
	});

	it('commits the files that are checked, with a message', async () => {
		await open({ changes: [makeGitChange('box/box.py'), makeGitChange('library.json')] });
		const submit = () => pane().querySelector<HTMLButtonElement>('button[type="submit"]')!;
		expect(text()).toContain('Box');
		expect(text()).toContain('Library & other files');
		expect(submit().disabled).toBe(true);
		expect(text()).toContain('Changes 2 of 2 selected');

		pane().querySelector<HTMLInputElement>('[aria-label="Commit library.json"]')!.click();
		const message = pane().querySelector('textarea')!;
		message.value = 'Widen';
		message.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		expect(text()).toContain('Changes 1 of 2 selected');
		expect(submit().disabled).toBe(false);
		mockApi.commitLibraryGit.mockResolvedValue({ ok: true, output: '', status: makeGitStatus() });
		submit().click();
		await settle();
		expect(mockApi.commitLibraryGit).toHaveBeenCalledWith('lib', { message: 'Widen', paths: ['box/box.py'] });
		expect(text()).toContain('Committed 1 file.');
		expect(sourceControl.commitMessage).toBe('');
	});

	it('compares a modified model with the last commit, also in a read-only library', async () => {
		const start = vi.spyOn(comparison, 'start').mockResolvedValue();
		studio.models = [makeModel('lib/box', { name: 'Box' }), makeModel('lib/cup', { name: 'Cup' })];
		await open({
			read_only: true,
			changes: [makeGitChange('box/box.py'), makeGitChange('cup/cup.py', 'untracked')],
		});
		const compare = (name: string) => button(`Compare ${name} with the last commit`)!;
		expect(compare('Cup').disabled).toBe(true);
		expect(compare('Cup').title).toContain('does not have this model yet');
		expect(compare('Box').getAttribute('aria-pressed')).toBe('false');
		compare('Box').click();
		expect(start).toHaveBeenCalledExactlyOnceWith('lib/box');
		start.mockRestore();
	});

	it('shows which model is compared, and ends that with the same button', async () => {
		mockApi.startComparison.mockReturnValue(new Promise(() => {}));
		mockApi.stopComparison.mockResolvedValue({ ok: true });
		studio.activeModelId = 'lib/box';
		await open({ changes: [makeGitChange('box/box.py')] });
		const compare = () => button('Compare Box with the last commit')!;
		compare().click();
		flushSync();
		expect(compare().getAttribute('aria-pressed')).toBe('true');
		compare().click();
		flushSync();
		expect(compare().getAttribute('aria-pressed')).toBe('false');
		expect(comparison.modelId).toBeNull();
		studio.activeModelId = null;
	});

	it('warns of a model that does not load', async () => {
		studio.models = [makeModel('lib/box', { name: 'Box', parse_error: 'SyntaxError' })];
		await open({ changes: [makeGitChange('box/box.py')] });
		expect(text()).toContain('Some models do not build Box');
		expect(text()).not.toContain('Unsaved slider values');
	});

	it('leaves a read-only library only Fetch and Pull', async () => {
		await open({ read_only: true, changes: [makeGitChange('box/box.py')] });
		expect(button('Fetch')!.disabled).toBe(false);
		expect(button('Pull')!.disabled).toBe(false);
		expect(button('Push')).toBeUndefined();
		expect(button('Sync')).toBeUndefined();
		expect(pane().querySelector('form, input[type="checkbox"]')).toBeNull();
		expect(text()).toContain('This library is read-only');
	});

	it('links to the branch and the pull requests of a repository on GitHub, also when read-only', async () => {
		const page = 'https://github.com/me/models';
		await open({ read_only: true, branch_url: `${page}/tree/main`, pull_requests_url: `${page}/pulls` });
		button('Open main on GitHub')!.click();
		expect(mockApi.openExternalUrl).toHaveBeenLastCalledWith(`${page}/tree/main`);
		mockApi.openExternalUrl.mockRejectedValueOnce(new ApiRequestError('No browser was found.', 500));
		button('Pull Requests')!.click();
		expect(mockApi.openExternalUrl).toHaveBeenLastCalledWith(`${page}/pulls`);
		await settle();
		expect(pane().querySelector('[role="alert"]')!.textContent).toContain('No browser was found.');
	});

	it('has the branch as text and no links without their addresses', async () => {
		await open();
		expect(pane().querySelector('.source-control__branch')!.tagName).toBe('SPAN');
		expect(button('Pull Requests')).toBeUndefined();
	});

	it('shows what git refused', async () => {
		await open();
		mockApi.pushLibraryGit.mockRejectedValue(new ApiRequestError('Permission denied (publickey).', 422));
		button('Push')!.click();
		await settle();
		const alert = pane().querySelector('[role="alert"]')!;
		expect(alert.textContent).toContain('Permission denied (publickey).');

		const refusal = new ApiRequestError('rejected', 422, 'git_error', undefined, undefined, 'push');
		mockApi.syncLibraryGit.mockRejectedValue(refusal);
		button('Sync')!.click();
		await settle();
		expect(text()).toContain('Pull succeeded, but Push failed.');
	});

	it('opens the diff of a file', async () => {
		await open({ changes: [makeGitChange('box/box.py')] });
		const diff = '@@ -1 +1 @@\n-width = 1\n+width = 2\n';
		mockApi.getLibraryGitDiff.mockResolvedValue({ path: 'box/box.py', diff, binary: false, truncated: false });
		pane().querySelector<HTMLButtonElement>('.source-control__file')!.click();
		await settle();
		expect(mockApi.getLibraryGitDiff).toHaveBeenCalledWith('lib', 'box/box.py');
		expect(document.querySelector('dialog[open] .git-diff__line--del')!.textContent).toContain('-width = 1');
		expect(document.querySelector('dialog[open] .git-diff__line--add')!.textContent).toContain('+width = 2');
	});

	describe('discarding the changes to a model', () => {
		const DISCARD = 'Discard the changes to Box';
		const dialog = () => document.querySelector('dialog[open]');
		const dialogText = () => dialog()!.textContent!.replace(/\s+/g, ' ');
		const confirm = () => dialog()!.querySelector<HTMLButtonElement>('.btn-error')!;

		it('shows what becomes of each file, and sends what was shown', async () => {
			const lid = { ...makeGitChange('box/lid.py', 'renamed'), orig_path: 'box/top.py' };
			const box = { ...makeGitChange('box/box.py', 'untracked'), moved_from: 'case.py', fingerprint: '9-1' };
			const notes = { ...makeGitChange('box/notes.md'), fingerprint: '7-2' };
			await open({ changes: [makeGitChange('case.py', 'deleted'), lid, notes, box] });
			button(DISCARD)!.click();
			flushSync();
			const [restored, trashed] = [...dialog()!.querySelectorAll('ul')].map((list) =>
				[...list.querySelectorAll('.font-mono')].map((path) => path.textContent),
			);
			expect(restored).toEqual(['case.py', 'box/top.py', 'box/notes.md']);
			expect(trashed).toEqual(['box/lid.py', 'box/box.py']);
			expect(dialogText()).toContain('case.py (renamed to box/box.py)');
			expect(dialogText()).toContain('box/box.py (renamed from case.py)');
			expect(dialogText()).toContain('This cannot be undone.');
			expect(dialogText()).toContain('You can bring the files on disk back from the Trash.');
			expect(mockApi.discardLibraryGit).not.toHaveBeenCalled();

			mockApi.listModels.mockResolvedValue({ ok: true, models: studio.models });
			mockApi.discardLibraryGit.mockResolvedValue({ ok: true, output: '', status: makeGitStatus() });
			confirm().click();
			await vi.waitFor(() => expect(text()).toContain('Discarded the changes to Box.'));
			expect(mockApi.discardLibraryGit).toHaveBeenCalledWith('lib', {
				model: 'lib/box',
				files: [
					{ path: 'case.py', status: 'deleted' },
					{ path: 'box/lid.py', orig_path: 'box/top.py', status: 'renamed' },
					{ path: 'box/notes.md', status: 'modified', fingerprint: '7-2' },
					{ path: 'box/box.py', moved_from: 'case.py', status: 'untracked', fingerprint: '9-1' },
				],
			});
			expect(dialog()).toBeNull();
		});

		it('warns about staged edits and unsaved values that the trash cannot restore', async () => {
			await open({ changes: [{ ...makeGitChange('box/box.py', 'added'), staged: true }] });
			const unsaved = vi.spyOn(studio, 'unsavedModelIds', 'get').mockReturnValue(new Set(['lib/box']));
			try {
				button(DISCARD)!.click();
				flushSync();
				expect(dialogText()).toContain('Any staged changes to these files will also be lost.');
				expect(dialogText()).toContain('Unsaved slider values for this model will be lost.');
			} finally {
				unsaved.mockRestore();
			}
		});

		it('shows the new list when the files have changed since', async () => {
			await open({ changes: [makeGitChange('box/box.py')] });
			button(DISCARD)!.click();
			flushSync();
			mockApi.discardLibraryGit.mockRejectedValue(
				new ApiRequestError('The files have changed. Check them again.', 409, 'files_changed'),
			);
			const changes = [makeGitChange('box/box.py'), makeGitChange('box/late.py', 'untracked')];
			mockApi.getLibraryGitStatus.mockResolvedValue(makeGitStatus({ changes }));
			confirm().click();
			await vi.waitFor(() => expect(dialogText()).toContain('The files have changed. Check them again.'));
			expect(dialogText()).toContain('box/late.py');
			expect(confirm().disabled).toBe(false);
		});

		it('is offered for models of a writable library only', async () => {
			await open({ changes: [makeGitChange('library.json')] });
			expect(pane().querySelector('.row-action')).toBeNull();
			sourceControl.detail = makeGitStatus({ read_only: true, changes: [makeGitChange('box/box.py')] });
			flushSync();
			expect(text()).toContain('Box');
			expect(button(DISCARD)).toBeUndefined();
		});

		it('waits for a conflict to be resolved', async () => {
			await open({ changes: [makeGitChange('box/box.py'), makeGitChange('box/lid.py', 'conflicted')] });
			expect(button(DISCARD)!.disabled).toBe(true);
			expect(button(DISCARD)!.title).toBe('Resolve the conflict in a terminal first');
		});
	});

	it('says when git is missing, and tries again', async () => {
		await open({ git_available: false, error_code: 'git_not_found', error: 'Git was not found on PATH.' });
		expect(text()).toContain('Git not found');
		expect(button('Fetch')).toBeUndefined();
		mockApi.getGitOverview.mockClear();
		button('Retry')!.click();
		expect(mockApi.getGitOverview).toHaveBeenCalledOnce();
	});

	it('offers the libraries that are in a repository when the open one is not', async () => {
		await open({ is_git_repo: false }, [makeGitStatus({ library_id: 'other', library_name: 'Other' })]);
		expect(text()).toContain('Lib is not in a git repository. Choose another library above.');
		expect(pane().querySelector('[aria-label="Library: Choose a library"]')).not.toBeNull();
		button('Other')!.click();
		flushSync();
		expect(sourceControl.libraryId).toBe('other');
		expect(button('Fetch')).toBeDefined();
	});
});
