import * as api from './api';
import { ApiRequestError } from './api';
import { comparison } from './comparisonState.svelte';
import { errorMessage } from './errors';
import { PANE_IDS } from './layout';
import { RequestSequence } from './requestSequence';
import { actionNotice, commitWarnings, discardOutcome, groupGitChanges, modelGitBadge } from './sourceControl';
import type { ActionSubject, DiscardOutcome, GitAction, GitChangeGroup, ModelGitBadge } from './sourceControl';
import { studio } from './studioState.svelte';
import type { GitActionResponse, GitDiffResponse, GitFileChange, GitLibraryStatus } from './types';
import { workspaceLayout } from './workspaceLayout.svelte';

/** Lets the events of one save, or a pull of many files, settle into one refresh. */
const REFRESH_DELAY_MS = 300;
/** How long the pane says that an action went well. What git refused stays until it is dismissed. */
const NOTICE_MS = 6000;

/** A model whose changes the user is asked about discarding, as they were when the list was last read. */
interface DiscardTarget {
	libraryId: string;
	libraryName: string;
	group: GitChangeGroup;
	outcome: DiscardOutcome;
	/** Set when the model itself is new, or at a new path, so that it goes too. */
	modelGoes: boolean;
}

interface ActionError {
	action: GitAction;
	message: string;
	code?: string;
	stage?: string;
	libraryId: string;
}

/**
 * The git repositories the libraries are in, for the Source Control pane, the status bar and the Explorer.
 * It only reads what is on this computer: a remote is asked when the user presses Fetch, Pull, Push or Sync.
 */
export class SourceControlState {
	/** The state of every library that is in a repository, without its commits. */
	overviewByLibrary = $state.raw<Record<string, GitLibraryStatus>>({});
	gitLibraries = $derived(Object.values(this.overviewByLibrary).filter((status) => status.is_git_repo));

	/** The library the user picked for the pane, '' to follow the open model. */
	selectedLibraryId = $state('');
	/** The library the pane shows, '' when the open model's is in no repository and none was picked. */
	libraryId = $derived(
		[this.selectedLibraryId, studio.activeModel?.library_id ?? ''].find((id) => this.isGitLibrary(id)) ?? '',
	);

	/** The full state of the pane's library, with its commits. */
	detail = $state.raw<GitLibraryStatus | null>(null);
	loadingDetail = $state(false);
	/** Why the pane's library could not be read. */
	detailError = $state('');
	/** What is known of the pane's library: all of it, or until that has loaded what the overview has. */
	status = $derived(
		this.detail?.library_id === this.libraryId ? this.detail : this.overviewByLibrary[this.libraryId],
	);

	busyAction = $state<GitAction | null>(null);
	/** What git said when it refused the last action. */
	actionError = $state.raw<ActionError | null>(null);
	private notice = $state.raw<{ libraryId: string; text: string } | null>(null);
	/** Why a page on GitHub could not be opened. */
	linkError = $state('');
	/** Confirms the last action in the pane's library. */
	actionNotice = $derived(this.notice?.libraryId === this.libraryId ? this.notice.text : '');

	/** Kept by library, so that no message is committed to another. */
	private commitMessages = $state<Record<string, string>>({});
	/** The changed files the user left out of the next commit, by library. */
	deselectedPaths = $state.raw<Record<string, ReadonlySet<string>>>({});

	/** The changed files that go in the next commit. A conflict has to be resolved first. */
	selectedPaths = $derived.by<string[]>(() => {
		const deselected = this.deselectedPaths[this.libraryId];
		return (this.status?.changes ?? [])
			.filter(({ path, status }) => status !== 'conflicted' && !deselected?.has(path))
			.map(({ path }) => path);
	});
	groups = $derived(groupGitChanges(this.status?.changes ?? [], studio.models, this.libraryId));
	warnings = $derived(
		commitWarnings({
			changes: this.status?.changes ?? [],
			selectedPaths: this.selectedPaths,
			models: studio.models,
			libraryId: this.libraryId,
			activeModelId: studio.activeModelId,
			activeModelFailed: studio.modelFailure !== null && studio.modelFailure.stage !== 'action',
			unsavedModelIds: studio.unsavedModelIds,
		}),
	);

	/** How the Explorer marks models with changed files, by model ID. */
	modelBadges = $derived.by<ReadonlyMap<string, ModelGitBadge>>(() => {
		const models = new Map(studio.models.map((model) => [model.id, model]));
		const badges = new Map<string, ModelGitBadge>();
		for (const { library_id, changes } of this.gitLibraries) {
			for (const { modelId, changes: own } of groupGitChanges(changes, studio.models, library_id)) {
				const model = models.get(modelId ?? '');
				const badge = model && modelGitBadge(model, own);
				if (badge) badges.set(model.id, badge);
			}
		}
		return badges;
	});

	/** The file whose diff is open. */
	diffTarget = $state.raw<{ libraryId: string; libraryName: string; change: GitFileChange } | null>(null);
	diffData = $state.raw<GitDiffResponse | null>(null);
	diffLoading = $state(false);
	diffError = $state('');
	diffOpen = $derived(this.diffTarget !== null);

	discardTarget = $state.raw<DiscardTarget | null>(null);
	/** Why the changes were not discarded, when the user has to look at them again. */
	discardError = $state('');

	private overviewSeq = new RequestSequence();
	private detailSeq = new RequestSequence();
	private diffSeq = new RequestSequence();
	private refreshTimer: ReturnType<typeof setTimeout> | undefined;

	get commitMessage(): string {
		return this.commitMessages[this.libraryId] ?? '';
	}

	set commitMessage(message: string) {
		this.commitMessages[this.libraryId] = message;
	}

	private isGitLibrary(id: string): boolean {
		return this.overviewByLibrary[id]?.is_git_repo ?? false;
	}

	/** A browser that opens the desktop app's page does not have the pane. */
	private paneOnScreen(): boolean {
		return PANE_IDS.includes('git') && workspaceLayout.isOnScreen('git');
	}

	/** Reads everything on screen again, once changes on disk have settled. */
	refreshSoon(): void {
		clearTimeout(this.refreshTimer);
		this.refreshTimer = setTimeout(() => void this.refresh(), REFRESH_DELAY_MS);
	}

	/** Reads the overview, and the pane's library if that is on screen. */
	async refresh(): Promise<void> {
		await Promise.all([this.refreshOverview(), this.paneOnScreen() && this.refreshDetail()]);
	}

	async refreshOverview(): Promise<void> {
		const ticket = this.overviewSeq.begin();
		try {
			const { libraries } = await api.getGitOverview();
			if (!this.overviewSeq.isLatest(ticket)) return;
			this.overviewByLibrary = Object.fromEntries(libraries.map((status) => [status.library_id, status]));
			libraries.forEach((status) => this.forgetUnchanged(status));
			comparison.gitChanged(this.overviewByLibrary);
		} catch {
			// What was known stays. The pane says what is wrong with the library it shows.
		}
	}

	async refreshDetail(libraryId = this.libraryId): Promise<void> {
		if (!libraryId) return;
		const ticket = this.detailSeq.begin();
		this.loadingDetail = true;
		try {
			const status = await api.getLibraryGitStatus(libraryId);
			if (this.detailSeq.isLatest(ticket)) this.takeDetail(status);
		} catch (err) {
			if (!this.detailSeq.isLatest(ticket)) return;
			this.detail = null;
			this.detailError = errorMessage(err);
		} finally {
			if (this.detailSeq.isLatest(ticket)) this.loadingDetail = false;
		}
	}

	private takeDetail(status: GitLibraryStatus): void {
		this.detail = status;
		this.detailError = '';
		this.overviewByLibrary = { ...this.overviewByLibrary, [status.library_id]: status };
		this.forgetUnchanged(status);
		comparison.gitChanged(this.overviewByLibrary);
	}

	/** A file left out of a commit is only left out while it stays changed. */
	private forgetUnchanged({ library_id, changes, error }: GitLibraryStatus): void {
		const deselected = this.deselectedPaths[library_id];
		if (!deselected || error) return;
		const still = changes.map(({ path }) => path).filter((path) => deselected.has(path));
		if (still.length < deselected.size) this.setDeselected(library_id, still);
	}

	private setDeselected(libraryId: string, paths: Iterable<string>): void {
		this.deselectedPaths = { ...this.deselectedPaths, [libraryId]: new Set(paths) };
	}

	/** Puts changed files of the pane's library in the next commit, or leaves them out. */
	selectPaths(paths: string[], selected: boolean): void {
		const deselected = new Set(this.deselectedPaths[this.libraryId]);
		for (const path of paths) {
			if (selected) deselected.delete(path);
			else deselected.add(path);
		}
		this.setDeselected(this.libraryId, deselected);
	}

	/** Another model was opened. The pane goes along to its library, if that is in a repository. */
	followModel(libraryId: string): void {
		if (this.isGitLibrary(libraryId)) this.selectedLibraryId = '';
	}

	fetch(): Promise<void> {
		return this.act('fetch', api.fetchLibraryGit);
	}

	pull(): Promise<void> {
		return this.act('pull', api.pullLibraryGit);
	}

	push(): Promise<void> {
		return this.act('push', api.pushLibraryGit);
	}

	sync(): Promise<void> {
		return this.act('sync', api.syncLibraryGit);
	}

	async commit(): Promise<void> {
		const { libraryId, selectedPaths: paths } = this;
		const message = this.commitMessage.trim();
		if (!message || paths.length === 0) return;
		await this.act(
			'commit',
			async (id) => {
				const resp = await api.commitLibraryGit(id, { message, paths });
				delete this.commitMessages[libraryId];
				return resp;
			},
			{ committed: paths.length },
		);
	}

	/** Asks before discarding a model's changes, showing what becomes of each file. */
	askToDiscard(group: GitChangeGroup): void {
		const { status } = this;
		if (!status) return;
		const outcome = discardOutcome(group.changes);
		const model = studio.models.find(({ id }) => id === group.modelId);
		this.discardError = '';
		this.discardTarget = {
			libraryId: status.library_id,
			libraryName: status.library_name,
			group,
			outcome,
			modelGoes: outcome.trashed.some(({ path }) => path === model?.rel_path),
		};
	}

	/** Discards the changes the user was asked about, or shows them again when they are others by now. */
	async discard(): Promise<void> {
		const { discardTarget: target } = this;
		if (!target?.group.modelId) return;
		const { modelId, label, changes } = target.group;
		const files = changes.map(({ path, orig_path, moved_from, status, fingerprint }) => ({
			path,
			orig_path,
			moved_from,
			status,
			fingerprint,
		}));
		// The open model closes when it goes, and the pane would no longer know which library to show.
		if (target.modelGoes) this.selectedLibraryId = target.libraryId;
		await this.act(
			'discard',
			() =>
				studio.deleteFiles(
					target.modelGoes ? [modelId] : [],
					() => api.discardLibraryGit(target.libraryId, { model: modelId, files }),
					'Failed to discard the changes',
				),
			{ model: label },
		);
		this.discardTarget = null;
		const group = this.groups.find((each) => each.modelId === modelId);
		if (this.actionError?.code !== 'files_changed' || !group) return;
		this.askToDiscard(group);
		this.discardError = this.actionError.message;
		this.actionError = null;
	}

	/** Runs one git command in the pane's library, and shows what became of it. */
	private async act(
		action: GitAction,
		run: (libraryId: string) => Promise<GitActionResponse>,
		subject?: ActionSubject,
	): Promise<void> {
		const { libraryId } = this;
		if (!libraryId || this.busyAction) return;
		this.busyAction = action;
		this.actionError = null;
		this.notice = null;
		try {
			const { status, output } = await run(libraryId);
			// The user may have picked another library meanwhile, whose state stays on screen.
			if (libraryId === this.libraryId) {
				this.detailSeq.begin();
				this.loadingDetail = false;
				this.takeDetail(status);
			}
			const notice = { libraryId, text: actionNotice(action, output, subject) };
			this.notice = notice;
			setTimeout(() => this.notice === notice && (this.notice = null), NOTICE_MS);
		} catch (err) {
			const refusal = err instanceof ApiRequestError ? { code: err.code, stage: err.stage } : {};
			this.actionError = { action, message: errorMessage(err), ...refusal, libraryId };
			// It may have done part of its work, as a sync that pulled and then could not push.
			if (libraryId === this.libraryId) await this.refreshDetail();
		} finally {
			this.busyAction = null;
			// Other libraries may be in the same repository.
			void this.refreshOverview();
		}
	}

	/** Opens one of the status's links in the user's browser. */
	async openPage(url: string): Promise<void> {
		this.linkError = '';
		try {
			await api.openExternalUrl(url);
		} catch (err) {
			this.linkError = errorMessage(err);
		}
	}

	async openDiff(change: GitFileChange): Promise<void> {
		const { status } = this;
		if (!status) return;
		const { library_id: libraryId, library_name: libraryName } = status;
		const ticket = this.diffSeq.begin();
		this.diffTarget = { libraryId, libraryName, change };
		this.diffData = null;
		this.diffError = '';
		this.diffLoading = true;
		try {
			const diff = await api.getLibraryGitDiff(libraryId, change.path);
			if (this.diffSeq.isLatest(ticket)) this.diffData = diff;
		} catch (err) {
			if (this.diffSeq.isLatest(ticket)) this.diffError = errorMessage(err);
		} finally {
			if (this.diffSeq.isLatest(ticket)) this.diffLoading = false;
		}
	}

	closeDiff(): void {
		this.diffSeq.begin();
		this.diffTarget = null;
		this.diffData = null;
		this.diffLoading = false;
	}

	/** Shows the Source Control pane, for a library if one is given. */
	openSourceControlForLibrary(libraryId = ''): void {
		if (libraryId) this.selectedLibraryId = libraryId;
		// The pane reads its library itself when it opens or changes to another.
		if (this.paneOnScreen()) void this.refreshDetail();
		else studio.showTab('git');
	}
}

export const sourceControl = new SourceControlState();
