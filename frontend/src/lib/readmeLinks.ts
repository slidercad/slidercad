import type { Library, ModelInfo } from './types';

/** The server renders links to the library's own files as `library:<slash path from its root>`. */
const LIBRARY_LINK_PREFIX = 'library:';

/** What clicking a link in a rendered README does. */
export type ReadmeLink =
	| { kind: 'web'; url: string }
	| { kind: 'heading'; id: string }
	| { kind: 'model'; model: ModelInfo; libraryPath: string }
	| { kind: 'file'; path: string; libraryPath: string }
	| { kind: 'none' };

function slashDir(relPath: string): string {
	const i = relPath.lastIndexOf('/');
	return i < 0 ? '' : relPath.slice(0, i);
}

/** Where a model's README sits: its own folder, as a slash path from the library root. */
export function modelReadmeDir(model: ModelInfo): string {
	return slashDir(model.rel_path);
}

/**
 * Where a model would live with a folder of its own (`<name>/<name>.py`), the
 * only layout whose README the app shows; null when it already lives there.
 */
export function modelOwnFolderPath(model: ModelInfo): string | null {
	const dir = slashDir(model.rel_path);
	const file = dir ? model.rel_path.slice(dir.length + 1) : model.rel_path;
	const stem = file.replace(/\.py$/, '');
	if (dir.split('/').pop() === stem) return null;
	return `${dir ? `${dir}/` : ''}${stem}/${file}`;
}

/** Joins a slash path from a library's root onto the root, in the root's own separator. */
export function libraryFilePath(root: string, relPath: string): string {
	if (!relPath) return root;
	const sep = root.includes('\\') && !root.includes('/') ? '\\' : '/';
	return root.replace(/[\\/]+$/, '') + sep + relPath.split('/').join(sep);
}

/**
 * Resolves an href from a rendered README. A link to a model's file, or to a
 * folder holding exactly one model, opens that model; any other library path
 * is a file or folder to show in the file manager.
 */
export function resolveReadmeLink(href: string, library: Library | undefined, models: ModelInfo[]): ReadmeLink {
	if (href.startsWith('https://')) return { kind: 'web', url: href };
	if (href.startsWith('#') && href.length > 1) return { kind: 'heading', id: href.slice(1) };
	if (!href.startsWith(LIBRARY_LINK_PREFIX) || !library) return { kind: 'none' };

	const libraryPath = href.slice(LIBRARY_LINK_PREFIX.length);
	const inLibrary = models.filter((m) => m.library_id === library.id);
	const byFile = inLibrary.find((m) => m.rel_path === libraryPath);
	const inFolder = inLibrary.filter((m) => slashDir(m.rel_path) === libraryPath);
	const model = byFile ?? (inFolder.length === 1 ? inFolder[0] : undefined);
	if (model) return { kind: 'model', model, libraryPath };
	return { kind: 'file', path: libraryFilePath(library.path, libraryPath), libraryPath };
}

/** The text shown when hovering a link: where it goes. */
export function readmeLinkTitle(link: ReadmeLink): string {
	switch (link.kind) {
		case 'web':
			return link.url;
		case 'model':
		case 'file':
			return link.libraryPath || '/';
		default:
			return '';
	}
}
