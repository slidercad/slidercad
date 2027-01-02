import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { GitFileChange, GitLibraryStatus } from './types';

vi.hoisted(() => {
	// Only the desktop app's window has the panes for this, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
});
vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import { ApiRequestError } from './api';
import { SourceControlState } from './sourceControlState.svelte';
import { studio } from './studioState.svelte';
import { makeGitChange, makeGitStatus, makeModel, mockApi } from './testing/studio';
import { workspaceLayout } from './workspaceLayout.svelte';

const lib = (parts: Partial<GitLibraryStatus> = {}) => makeGitStatus(parts);
const other = (parts: Partial<GitLibraryStatus> = {}) => makeGitStatus({ library_id: 'other', ...parts });

describe('SourceControlState', () => {
	let state: SourceControlState;
	const load = async (...libraries: GitLibraryStatus[]) => {
		mockApi.getGitOverview.mockResolvedValue({ libraries });
		await state.refreshOverview();
	};

	beforeEach(() => {
		vi.resetAllMocks();
		workspaceLayout.collapse(['git']);
		studio.models = [makeModel('lib/box')];
		studio.activeModel = studio.models[0];
		state = new SourceControlState();
	});

	it('follows the open model, until the user picks a library', async () => {
		await load(lib(), other());
		expect(state.libraryId).toBe('lib');
		state.selectedLibraryId = 'other';
		expect(state.libraryId).toBe('other');

		// A model from outside any repository changes nothing. One from a repository takes the pane along.
		state.followModel('plain');
		expect(state.libraryId).toBe('other');
		state.followModel('lib');
		expect(state.libraryId).toBe('lib');
	});

	it('shows nothing for a model outside any repository', async () => {
		await load(other());
		expect(state.libraryId).toBe('');
		expect(state.status).toBeUndefined();
	});

	it('never lets an earlier answer replace a later one', async () => {
		let answerFirst!: (value: { libraries: GitLibraryStatus[] }) => void;
		mockApi.getGitOverview.mockReturnValueOnce(new Promise((resolve) => (answerFirst = resolve)));
		const first = state.refreshOverview();
		await load(lib({ branch: 'new' }));
		answerFirst({ libraries: [lib({ branch: 'old' })] });
		await first;
		expect(state.overviewByLibrary.lib.branch).toBe('new');
	});

	it('marks the models with changed files', async () => {
		studio.models = [makeModel('lib/box'), makeModel('lib/cup'), makeModel('lib/lid')];
		await load(lib({ changes: [makeGitChange('box/box.py'), makeGitChange('cup/cup.py', 'untracked')] }));
		expect([...state.modelBadges]).toEqual([
			['lib/box', 'modified'],
			['lib/cup', 'new'],
		]);
	});

	it('selects every change but conflicts, and remembers what was left out while it stays changed', async () => {
		const changes = [makeGitChange('a'), makeGitChange('b'), makeGitChange('c', 'conflicted')];
		await load(lib({ changes }));
		expect(state.selectedPaths).toEqual(['a', 'b']);
		state.selectPaths(['a'], false);
		await load(lib({ changes: [...changes, makeGitChange('d')] }));
		expect(state.selectedPaths).toEqual(['b', 'd']);

		await load(lib({ changes: [], error: 'busy' }));
		await load(lib({ changes }));
		expect(state.selectedPaths).toEqual(['b']);

		await load(lib());
		await load(lib({ changes }));
		expect(state.selectedPaths).toEqual(['a', 'b']);
	});

	it('commits the selected files, and keeps a message with its library', async () => {
		await load(lib({ changes: [makeGitChange('a'), makeGitChange('b')] }), other());
		state.selectPaths(['b'], false);
		state.commitMessage = ' Widen the box ';
		state.selectedLibraryId = 'other';
		expect(state.commitMessage).toBe('');
		state.selectedLibraryId = '';

		mockApi.commitLibraryGit.mockResolvedValue({ ok: true, output: '', status: lib({ ahead: 1 }) });
		await state.commit();
		expect(mockApi.commitLibraryGit).toHaveBeenCalledWith('lib', { message: 'Widen the box', paths: ['a'] });
		expect(state.commitMessage).toBe('');
		expect(state.detail?.ahead).toBe(1);
		expect(state.actionNotice).toBe('Committed 1 file.');
		expect(state.busyAction).toBeNull();
	});

	it('says that an action went well for a moment, and what git refused until it is dismissed', async () => {
		await load(lib());
		vi.useFakeTimers();
		try {
			mockApi.fetchLibraryGit.mockResolvedValue({ ok: true, output: '', status: lib() });
			await state.fetch();
			vi.advanceTimersByTime(4000);
			await state.fetch();
			vi.advanceTimersByTime(4000);
			expect(state.actionNotice, 'the second one, though the time of the first is up').toBe('Fetched.');
			vi.advanceTimersByTime(4000);
			expect(state.actionNotice).toBe('');

			mockApi.pushLibraryGit.mockRejectedValue(new ApiRequestError('rejected', 422));
			await state.push();
			vi.advanceTimersByTime(60_000);
			expect(state.actionError?.message).toBe('rejected');
		} finally {
			vi.useRealTimers();
		}
	});

	it('keeps the message and what git said when a commit fails', async () => {
		await load(lib({ changes: [makeGitChange('a')] }));
		state.commitMessage = 'Try';
		mockApi.commitLibraryGit.mockRejectedValue(new ApiRequestError('hook failed\nline 2', 422, 'git_error'));
		mockApi.getLibraryGitStatus.mockResolvedValue(lib());
		await state.commit();
		expect(state.commitMessage).toBe('Try');
		expect(state.actionError).toMatchObject({
			message: 'hook failed\nline 2',
			code: 'git_error',
			libraryId: 'lib',
		});
	});

	it('shows what a sync pulled when the push then failed', async () => {
		await load(lib({ behind: 2 }));
		const refusal = new ApiRequestError('rejected', 422, 'git_error', undefined, undefined, 'push');
		mockApi.syncLibraryGit.mockRejectedValue(refusal);
		mockApi.getLibraryGitStatus.mockResolvedValue(lib({ behind: 0, ahead: 1 }));
		await state.sync();
		await vi.waitFor(() => expect(state.status).toMatchObject({ behind: 0, ahead: 1 }));
		expect(state.actionError?.stage).toBe('push');
	});

	it('leaves another library on screen that was picked while an action ran', async () => {
		await load(lib(), other());
		mockApi.fetchLibraryGit.mockImplementation(async () => {
			state.selectedLibraryId = 'other';
			return { ok: true, output: '', status: lib({ behind: 1 }) };
		});
		await state.fetch();
		expect(state.status?.library_id).toBe('other');
		expect(state.actionNotice).toBe('');
	});

	it('reads only what is on this computer when it refreshes, and the commits only for an open pane', async () => {
		await load(lib());
		mockApi.getLibraryGitStatus.mockResolvedValue(lib());
		await state.refresh();
		expect(mockApi.getLibraryGitStatus).not.toHaveBeenCalled();
		workspaceLayout.show('git');
		await state.refresh();
		expect(mockApi.getLibraryGitStatus).toHaveBeenCalledWith('lib');
		expect(mockApi.fetchLibraryGit).not.toHaveBeenCalled();
	});

	describe('discarding', () => {
		const py = makeGitChange('box/box.py', 'untracked');
		const readme = makeGitChange('box/README.md');
		const ask = async (...changes: GitFileChange[]) => {
			await load(lib({ changes }));
			state.askToDiscard(state.groups[0]);
		};
		beforeEach(() => {
			studio.activeModelId = 'lib/box';
			mockApi.listModels.mockResolvedValue({ ok: true, models: [] });
		});
		afterEach(() => studio.clearActiveModel());

		it('closes the open model when its own file goes to the trash, and stays with its library', async () => {
			await ask(py);
			expect(state.discardTarget?.modelGoes).toBe(true);
			mockApi.discardLibraryGit.mockImplementation(async () => {
				expect(studio.activeModel, 'closed before its file goes').toBeNull();
				return { ok: true, output: '', status: lib() };
			});
			await state.discard();
			expect(state.discardTarget).toBeNull();
			expect(state.libraryId).toBe('lib');
			expect(state.status?.changes).toEqual([]);
			expect(state.actionNotice).toBe('Discarded the changes to box.');
		});

		it('leaves the open model open when only other files change', async () => {
			await ask(readme);
			mockApi.discardLibraryGit.mockResolvedValue({ ok: true, output: '', status: lib() });
			await state.discard();
			expect(studio.activeModelId).toBe('lib/box');
		});

		it('shows the changes again when they are others by now', async () => {
			await ask(readme);
			mockApi.discardLibraryGit.mockRejectedValue(
				new ApiRequestError('The files changed.', 409, 'files_changed'),
			);
			mockApi.getLibraryGitStatus.mockResolvedValueOnce(lib({ changes: [readme, py] }));
			await state.discard();
			expect(state.discardTarget?.group.changes).toEqual([readme, py]);
			expect(state.discardError).toBe('The files changed.');
			expect(state.actionError).toBeNull();

			mockApi.getLibraryGitStatus.mockResolvedValueOnce(lib());
			await state.discard();
			expect(state.discardTarget, 'nothing is left to discard').toBeNull();
			expect(state.actionError?.message).toBe('The files changed.');
		});

		it('reads the state again when it fails part of the way', async () => {
			await ask(readme);
			mockApi.discardLibraryGit.mockRejectedValue(new ApiRequestError('The trash is full.', 500, 'trash_failed'));
			mockApi.getLibraryGitStatus.mockResolvedValue(lib({ changes: [py] }));
			await state.discard();
			expect(state.discardTarget).toBeNull();
			expect(state.status?.changes).toEqual([py]);
			expect(state.actionError).toMatchObject({ action: 'discard', message: 'The trash is full.' });
		});
	});

	it('ignores the diff of a file that was closed', async () => {
		await load(lib());
		let answer!: (value: unknown) => void;
		mockApi.getLibraryGitDiff.mockReturnValue(new Promise((resolve) => (answer = resolve)));
		const opened = state.openDiff(makeGitChange('a'));
		expect(state.diffOpen).toBe(true);
		state.closeDiff();
		answer({ path: 'a', diff: '+x', binary: false, truncated: false });
		await opened;
		expect([state.diffOpen, state.diffData, state.diffLoading]).toEqual([false, null, false]);
	});

	it('opens the pane for a library', async () => {
		await load(lib(), other());
		state.openSourceControlForLibrary('other');
		expect(state.libraryId).toBe('other');
		expect(workspaceLayout.isOnScreen('git')).toBe(true);
	});
});
