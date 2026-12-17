import { describe, expect, it } from 'vitest';
import { libraryFilePath, modelOwnFolderPath, readmeLinkTitle, resolveReadmeLink } from './readmeLinks';
import type { Library, ModelInfo } from './types';

const library: Library = { id: 'demo', name: 'Demo', path: '/home/me/demo' };

function model(relPath: string, libraryId = 'demo'): ModelInfo {
	return { id: `${libraryId}/${relPath}`, library_id: libraryId, rel_path: relPath } as ModelInfo;
}

const models = [
	model('gridfinity_bin/gridfinity_bin.py'),
	model('specs/magnet_disc/magnet_disc.py'),
	model('parts/clip.py'),
	model('parts/hook.py'),
	model('specs/magnet_disc/magnet_disc.py', 'other'),
];

describe('resolveReadmeLink', () => {
	it('opens web links and scrolls to headings', () => {
		expect(resolveReadmeLink('https://slidercad.com', library, models)).toEqual({
			kind: 'web',
			url: 'https://slidercad.com',
		});
		expect(resolveReadmeLink('#readme-usage', library, models)).toEqual({ kind: 'heading', id: 'readme-usage' });
	});

	it('opens a model from its file or its own folder', () => {
		const byFile = resolveReadmeLink('library:gridfinity_bin/gridfinity_bin.py', library, models);
		const byFolder = resolveReadmeLink('library:specs/magnet_disc', library, models);
		expect(byFile.kind === 'model' && byFile.model.id).toBe('demo/gridfinity_bin/gridfinity_bin.py');
		expect(byFolder.kind === 'model' && byFolder.model.id).toBe('demo/specs/magnet_disc/magnet_disc.py');
	});

	it('treats a folder of several models, or any other path, as a file', () => {
		expect(resolveReadmeLink('library:parts', library, models)).toEqual({
			kind: 'file',
			path: '/home/me/demo/parts',
			libraryPath: 'parts',
		});
		expect(resolveReadmeLink('library:LICENSE', library, models)).toMatchObject({ kind: 'file' });
	});

	it('ignores anything else', () => {
		expect(resolveReadmeLink('http://example.com', library, models)).toEqual({ kind: 'none' });
		expect(resolveReadmeLink('library:x', undefined, models)).toEqual({ kind: 'none' });
		expect(resolveReadmeLink('#', library, models)).toEqual({ kind: 'none' });
	});
});

describe('libraryFilePath', () => {
	it('joins in the root’s own separator', () => {
		expect(libraryFilePath('/home/me/demo/', 'a/b.py')).toBe('/home/me/demo/a/b.py');
		expect(libraryFilePath('C:\\Users\\me\\demo', 'a/b.py')).toBe('C:\\Users\\me\\demo\\a\\b.py');
		expect(libraryFilePath('/home/me/demo', '')).toBe('/home/me/demo');
	});
});

describe('readmeLinkTitle', () => {
	it('shows where a link goes', () => {
		expect(readmeLinkTitle({ kind: 'web', url: 'https://x.test' })).toBe('https://x.test');
		expect(readmeLinkTitle({ kind: 'file', path: '/r', libraryPath: '' })).toBe('/');
		expect(readmeLinkTitle({ kind: 'heading', id: 'x' })).toBe('');
	});
});

describe('modelOwnFolderPath', () => {
	it('is null for a model already in its own folder', () => {
		expect(modelOwnFolderPath(model('gridfinity_bin/gridfinity_bin.py'))).toBeNull();
		expect(modelOwnFolderPath(model('specs/magnet_disc/magnet_disc.py'))).toBeNull();
	});

	it('names the own folder for a loose model file', () => {
		expect(modelOwnFolderPath(model('box.py'))).toBe('box/box.py');
		expect(modelOwnFolderPath(model('parts/clip.py'))).toBe('parts/clip/clip.py');
	});
});
