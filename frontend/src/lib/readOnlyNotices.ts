import type { Library, ReadOnlyChangedFile, ReadOnlyLibraryChange } from './types';

/**
 * A read-only library is replaced when it updates, but an AI agent (or a person)
 * can still drop files into it. The server reports those once per library per
 * burst; the app shows one notice per library, offering to move new models to a
 * writable library. This is the notice's state and wording.
 */

/** The most file names a message spells out before it counts them. */
const MAX_NAMED_FILES = 3;

/**
 * The notices to show after `event`: its library's notice gains the new files
 * (a later change to a file replaces the earlier one; an added file stays added).
 * A library whose notice was already dismissed or acted on (`handled`) stays quiet
 * for the rest of the session.
 */
export function addReadOnlyChange(
	notices: ReadOnlyLibraryChange[],
	handled: ReadonlySet<string>,
	event: ReadOnlyLibraryChange,
): ReadOnlyLibraryChange[] {
	if (handled.has(event.library_id) || event.files.length === 0) return notices;
	const existing = notices.find((n) => n.library_id === event.library_id);
	if (!existing) return [...notices, event];

	const byPath = new Map<string, ReadOnlyChangedFile>(existing.files.map((f) => [f.path, f]));
	for (const file of event.files) {
		const earlier = byPath.get(file.path);
		byPath.set(file.path, earlier?.change === 'added' ? earlier : file);
	}
	const merged: ReadOnlyLibraryChange = {
		...event,
		files: [...byPath.values()].sort((a, b) => a.path.localeCompare(b.path)),
		// Files either event left unlisted (past the server's cap) still count.
		total: byPath.size + unlisted(existing) + unlisted(event),
	};
	return notices.map((n) => (n.library_id === event.library_id ? merged : n));
}

function unlisted(change: ReadOnlyLibraryChange): number {
	return Math.max(0, change.total - change.files.length);
}

/** `notices` without the one for `libraryId`. */
export function removeReadOnlyNotice(notices: ReadOnlyLibraryChange[], libraryId: string): ReadOnlyLibraryChange[] {
	return notices.filter((n) => n.library_id !== libraryId);
}

/**
 * The new model files a move can take out: Python files that were added. An edited
 * file belongs to the library (others may import it), so it never moves.
 */
export function movablePaths(notice: ReadOnlyLibraryChange): string[] {
	return notice.files.filter((f) => f.change === 'added' && f.path.endsWith('.py')).map((f) => f.path);
}

/** Where a move goes: the first library that is not read-only. */
export function moveTarget(libraries: Library[]): Library | null {
	return libraries.find((l) => !l.read_only) ?? null;
}

function joinNames(names: string[]): string {
	if (names.length === 1) return names[0];
	return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
}

function describeFiles(files: ReadOnlyChangedFile[], total: number): string {
	if (total === 1) return files[0].path;
	if (total <= MAX_NAMED_FILES && files.length === total) return joinNames(files.map((f) => f.path));
	return `${total} files`;
}

/**
 * The notice's sentence: what happened, why it matters, and (when the added
 * files can move to `target`) the question the Move button answers.
 */
export function noticeMessage(notice: ReadOnlyLibraryChange, target: Library | null): string {
	const added = notice.files.filter((f) => f.change === 'added');
	const modified = notice.files.filter((f) => f.change === 'modified');
	const reason = `${notice.library_name}, which is read-only and replaced when it updates`;

	if (modified.length === 0) {
		const many = notice.total > 1;
		const question = target ? ` Move ${many ? 'them' : 'it'} to ${target.name}?` : '';
		return `${describeFiles(added, notice.total)} ${many ? 'were' : 'was'} added to ${reason}.${question}`;
	}
	if (added.length === 0) {
		const many = notice.total > 1;
		return `${describeFiles(modified, notice.total)} ${many ? 'were' : 'was'} changed in ${reason}, so ${many ? 'those changes' : 'that change'} will be lost.`;
	}
	const movable = movablePaths(notice);
	const question =
		target && movable.length > 0
			? ` Move the ${movable.length === 1 ? 'new file' : `${movable.length} new files`} to ${target.name}?`
			: '';
	return `${notice.total} files were added or changed in ${reason}.${question}`;
}

/** The confirmation shown before unlocking a library. */
export function unlockWarning(libraryName: string): string {
	return `Unlock ${libraryName}? When it updates, the update will overwrite any changes made there.`;
}
