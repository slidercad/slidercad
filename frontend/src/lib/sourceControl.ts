/**
 * What the Source Control pane, the status bar and the Explorer make of a library's git status. Pure
 * functions; sourceControlState.svelte.ts holds the state.
 */

import { STATUS_BADGES } from './statusBadges';
import { modelRole, type ExplorerRole } from './modelTree';
import type { GitFileChange, GitFileStatus, GitLibraryStatus, ModelInfo } from './types';

export type GitAction = 'fetch' | 'pull' | 'push' | 'sync' | 'commit' | 'discard';

type StatusTone = 'warning' | 'success' | 'error' | 'info';

const STATUS_META: Record<GitFileStatus, { letter: string; label: string; tone: StatusTone }> = {
	modified: { letter: 'M', ...STATUS_BADGES.modified },
	added: { letter: 'A', label: 'Added', tone: 'success' },
	deleted: { letter: 'D', label: 'Deleted', tone: 'error' },
	renamed: { letter: 'R', label: 'Renamed', tone: 'info' },
	untracked: { letter: 'U', label: 'Untracked', tone: 'success' },
	conflicted: { letter: '!', label: 'Conflicted', tone: 'error' },
};

export function statusMeta(status: GitFileStatus) {
	return STATUS_META[status];
}

/** The changed files of one model, or with no model those of the library itself. */
export interface GitChangeGroup {
	modelId?: string;
	label: string;
	role?: ExplorerRole;
	changes: GitFileChange[];
}

const OTHER_FILES_LABEL = 'Library & other files';

/** The folder a path is in, '' for the library's own. */
function dirOf(path: string): string {
	return path.slice(0, Math.max(0, path.lastIndexOf('/')));
}

/**
 * Finds the model a file belongs to: its own `.py`, the `.presets.json` beside that, and for a model with a
 * folder of its own (`box/box.py`, with no other model beside it) everything in there. The other files of a
 * folder that several models share belong to none of them.
 */
function modelOwners(models: ModelInfo[], libraryId: string): (path: string) => ModelInfo | undefined {
	const inLibrary = models.filter((model) => model.library_id === libraryId);
	const byFile = new Map<string, ModelInfo>();
	const byFolder = new Map<string, ModelInfo[]>();
	for (const model of inLibrary) {
		byFile.set(model.rel_path, model);
		byFile.set(model.rel_path.replace(/\.py$/, '.presets.json'), model);
		const dir = dirOf(model.rel_path);
		byFolder.set(dir, [...(byFolder.get(dir) ?? []), model]);
	}
	const folderOwner = (dir: string) => {
		const [model, ...others] = byFolder.get(dir) ?? [];
		if (!model || others.length > 0) return undefined;
		const name = dir.split('/').pop();
		return model.rel_path === `${dir}/${name}.py` ? model : undefined;
	};
	return (path) => {
		const own = byFile.get(path);
		if (own) return own;
		for (let dir = dirOf(path); dir; dir = dirOf(dir)) {
			const owner = folderOwner(dir);
			if (owner) return owner;
		}
		return undefined;
	};
}

/** Where deleted files are now that were moved without telling git, by the path they had. */
function movedPaths(changes: GitFileChange[]): Map<string, string> {
	return new Map(changes.flatMap(({ path, moved_from }) => (moved_from ? [[moved_from, path] as const] : [])));
}

/**
 * The changed files by the model they belong to, in the order of the models' names, then the rest. One that
 * was moved is at its old path too, and that belongs to the model it is part of now.
 */
export function groupGitChanges(changes: GitFileChange[], models: ModelInfo[], libraryId: string): GitChangeGroup[] {
	const ownerOf = modelOwners(models, libraryId);
	const moved = movedPaths(changes);
	const groups = new Map<string, GitChangeGroup>();
	const others: GitFileChange[] = [];
	for (const change of changes) {
		const model = ownerOf(moved.get(change.path) ?? change.path) ?? ownerOf(change.path);
		if (!model) {
			others.push(change);
			continue;
		}
		const group = groups.get(model.id) ?? {
			modelId: model.id,
			label: model.name,
			role: modelRole(model),
			changes: [],
		};
		group.changes.push(change);
		groups.set(model.id, group);
	}
	const sorted = [...groups.values()].sort((a, b) => a.label.localeCompare(b.label));
	return others.length > 0 ? [...sorted, { label: OTHER_FILES_LABEL, changes: others }] : sorted;
}

export type ModelGitBadge = 'new' | 'modified';

/** How the Explorer marks a model with these changed files of its own: new when git has none of it yet. */
export function modelGitBadge(model: Pick<ModelInfo, 'rel_path'>, own: GitFileChange[]): ModelGitBadge | null {
	if (own.length === 0) return null;
	const isNew = ({ status }: GitFileChange) => status === 'untracked' || status === 'added';
	return own.every(isNew) && own.some(({ path }) => path === model.rel_path) ? 'new' : 'modified';
}

export interface CommitWarnings {
	/** The names of the models to commit that do not load or build. */
	failingModels: string[];
	/** The names of the library's models with values that no preset has. */
	unsavedModels: string[];
}

/** What to warn of before the selected files are committed. */
export function commitWarnings({
	changes,
	selectedPaths,
	models,
	libraryId,
	activeModelId,
	activeModelFailed,
	unsavedModelIds,
}: {
	changes: GitFileChange[];
	selectedPaths: string[];
	models: ModelInfo[];
	libraryId: string;
	activeModelId: string | null;
	activeModelFailed: boolean;
	unsavedModelIds: ReadonlySet<string>;
}): CommitWarnings {
	if (selectedPaths.length === 0) return { failingModels: [], unsavedModels: [] };
	const selected = changes.filter(({ path }) => selectedPaths.includes(path));
	const committed = new Set(groupGitChanges(selected, models, libraryId).map(({ modelId }) => modelId));
	const namesOf = (matches: (model: ModelInfo) => boolean) =>
		models.filter((model) => model.library_id === libraryId && matches(model)).map(({ name }) => name);
	return {
		failingModels: namesOf(
			({ id, parse_error }) =>
				committed.has(id) && (Boolean(parse_error) || (activeModelFailed && id === activeModelId)),
		),
		unsavedModels: namesOf(({ id }) => unsavedModelIds.has(id)),
	};
}

export const RESOLVE_CONFLICT_FIRST = 'Resolve the conflict in a terminal first';

export function hasConflict(changes: GitFileChange[]): boolean {
	return changes.some(({ status }) => status === 'conflicted');
}

export interface DiscardedFile {
	path: string;
	/** What is worth knowing of the file besides, such as its other name. */
	note?: string;
}

export interface DiscardOutcome {
	/** Files that are again as the last commit has them. What they hold now is lost. */
	restored: DiscardedFile[];
	/** New files, which git has no copy of. */
	trashed: DiscardedFile[];
}

/** What discarding these changes does to each file. A renamed one comes back where it was. */
export function discardOutcome(changes: GitFileChange[]): DiscardOutcome {
	const outcome: DiscardOutcome = { restored: [], trashed: [] };
	const moved = movedPaths(changes);
	for (const { path, orig_path, moved_from, status } of changes) {
		if (orig_path) outcome.restored.push({ path: orig_path, note: `renamed to ${path}` });
		if (status === 'renamed' || status === 'untracked' || status === 'added') {
			const from = orig_path ?? moved_from;
			outcome.trashed.push({ path, note: from && `renamed from ${from}` });
		} else if (!orig_path) {
			// One that was renamed and then deleted only comes back under its old name.
			const to = moved.get(path);
			outcome.restored.push({ path, note: to && `renamed to ${to}` });
		}
	}
	return outcome;
}

export interface DiffLine {
	kind: 'meta' | 'hunk' | 'add' | 'del' | 'context';
	/** The line as git has it, with its marker. */
	text: string;
	oldLine?: number;
	newLine?: number;
}

const HUNK = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/;

/** The lines of a unified diff, numbered as in the old and the new file. */
export function parseUnifiedDiff(diff: string): DiffLine[] {
	const lines = diff.split('\n');
	if (lines[lines.length - 1] === '') lines.pop();
	let oldLine = 0;
	let newLine = 0;
	// What is left of the hunk tells a removed line "-- x" from the header "--- x".
	let oldLeft = 0;
	let newLeft = 0;
	return lines.map((text): DiffLine => {
		if (oldLeft > 0 || newLeft > 0) {
			const marker = text[0];
			if (marker === '+') {
				newLeft--;
				return { kind: 'add', text, newLine: newLine++ };
			}
			if (marker === '-') {
				oldLeft--;
				return { kind: 'del', text, oldLine: oldLine++ };
			}
			if (marker !== '\\') {
				oldLeft--;
				newLeft--;
				return { kind: 'context', text, oldLine: oldLine++, newLine: newLine++ };
			}
			return { kind: 'meta', text };
		}
		const hunk = HUNK.exec(text);
		if (!hunk) return { kind: 'meta', text };
		oldLine = Number(hunk[1]);
		oldLeft = Number(hunk[2] ?? 1);
		newLine = Number(hunk[3]);
		newLeft = Number(hunk[4] ?? 1);
		return { kind: 'hunk', text };
	});
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** How long ago something was, such as "5m ago", or its date when that is over a month. */
export function formatRelativeTime(iso: string, now = Date.now()): string {
	const at = new Date(iso);
	const age = now - at.getTime();
	if (Number.isNaN(age)) return '';
	if (age < MINUTE) return 'just now';
	if (age < HOUR) return `${Math.floor(age / MINUTE)}m ago`;
	if (age < DAY) return `${Math.floor(age / HOUR)}h ago`;
	if (age < 30 * DAY) return `${Math.floor(age / DAY)}d ago`;
	return at.toLocaleDateString();
}

/** The line that says when the remote was last asked. */
export function formatLastFetched(iso: string | undefined, now?: number): string {
	return iso ? `Last fetched ${formatRelativeTime(iso, now)}` : 'Not fetched yet';
}

function countOf(count: number, noun: string): string {
	return `${count} ${noun}${count === 1 ? '' : 's'}`;
}

/** What the status bar says about a library's repository, or null when it is in none. */
export function statusBarSummary(status: GitLibraryStatus | undefined) {
	if (!status?.is_git_repo) return null;
	const { branch, detached, ahead, behind, changes, git_available, error } = status;
	const facts = [detached ? `Detached at ${branch}` : `Branch ${branch}`];
	if (!git_available) facts.push('git was not found');
	else if (error) facts.push('git could not read the repository');
	else {
		facts.push(changes.length > 0 ? countOf(changes.length, 'uncommitted change') : 'no uncommitted changes');
		if (ahead > 0) facts.push(`${countOf(ahead, 'commit')} to push`);
		if (behind > 0) facts.push(`${countOf(behind, 'commit')} to pull`);
	}
	return {
		branch,
		changed: changes.length,
		ahead,
		behind,
		problem: !git_available || Boolean(error),
		title: `${facts.join(', ')}. Open Source Control`,
	};
}

/** What an action was about, as its confirmation names it. */
export interface ActionSubject {
	/** How many files were committed. */
	committed?: number;
	/** The model whose changes were discarded. */
	model?: string;
}

/** The confirmation of an action that went well. `output` is what git printed, in English. */
export function actionNotice(
	action: GitAction,
	output: string,
	{ committed = 0, model = '' }: ActionSubject = {},
): string {
	switch (action) {
		case 'commit':
			return `Committed ${countOf(committed, 'file')}.`;
		case 'discard':
			return `Discarded the changes to ${model}.`;
		case 'fetch':
			return 'Fetched.';
		case 'pull':
			return /already up.to.date/i.test(output) ? 'Already up to date.' : 'Pulled.';
		case 'push':
			return /everything up.to.date/i.test(output) ? 'Nothing to push.' : 'Pushed.';
		case 'sync':
			return 'Synced.';
	}
}
