import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ExplorerItem } from '../lib/explorerDrag';
import { buildModelTree } from '../lib/modelTree';
import { studio } from '../lib/studioState.svelte';
import { makeHelper, makeModel } from '../lib/testing/studio';
import type { TreeFolderNode } from '../lib/modelTree';
import ExplorerContextMenu from './ExplorerContextMenu.svelte';

const model = makeModel('lib/parts/box', { folders: ['parts'], folder_labels: ['Parts'] });
const [library] = buildModelTree([{ id: 'lib', name: 'Lib', path: '/lib' }], [model], {});
const ITEMS: Record<string, ExplorerItem> = {
	model: { kind: 'model', model },
	helper: { kind: 'helper', helper: makeHelper('lib', 'helpers/screws.py') },
	folder: { kind: 'folder', node: library.children[0] as TreeFolderNode },
};

describe('ExplorerContextMenu', () => {
	let menu: Record<string, unknown> | undefined;
	const onRenameItem = vi.fn();
	const onCopyItem = vi.fn();
	const items = () => [...document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
	const item = (label: string) => items().find((each) => each.textContent!.trim() === label);

	function open(target: ExplorerItem, { readOnly = false, desktop = true } = {}) {
		studio.hasDesktop = desktop;
		studio.config = {
			...studio.config,
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib', read_only: readOnly }],
		};
		menu = mount(ExplorerContextMenu, {
			target: document.body,
			props: { open: true, x: 0, y: 0, target, onClose: () => {}, onRenameItem, onCopyItem },
		});
		flushSync();
	}

	beforeEach(() => {
		HTMLElement.prototype.showPopover ??= () => {};
		HTMLElement.prototype.hidePopover ??= () => {};
	});

	afterEach(async () => {
		if (menu) await unmount(menu);
		menu = undefined;
		onRenameItem.mockReset();
		onCopyItem.mockReset();
		studio.moveTarget = null;
		studio.hasDesktop = false;
		document.body.innerHTML = '';
		vi.restoreAllMocks();
	});

	it.each(Object.keys(ITEMS))('renames, moves and deletes a %s, unless its library is read-only', async (kind) => {
		const fsLabels = kind === 'folder' ? ['Rename', 'Move', 'Delete'] : ['Rename', 'Move', 'Copy', 'Delete'];
		open(ITEMS[kind]);
		for (const label of fsLabels) expect(item(label)?.disabled, label).toBe(false);
		expect(
			items()
				.slice(-fsLabels.length)
				.map((each) => each.textContent!.trim()),
		).toEqual(fsLabels);
		expect(item('Delete')?.classList.contains('menu-list__item--danger')).toBe(true);
		if (kind === 'folder') expect(item('Copy')).toBeUndefined();
		await unmount(menu!);
		open(ITEMS[kind], { readOnly: true });
		for (const label of fsLabels) {
			expect(item(label)?.disabled, label).toBe(true);
			expect(item(label)?.title).toContain('read-only');
		}
	});

	it.each(Object.keys(ITEMS))('cannot delete a %s without a trash', (kind) => {
		open(ITEMS[kind], { desktop: false });
		expect(item('Delete')?.disabled).toBe(true);
		expect(item('Delete')?.title).toBe('Desktop only');
		expect(item('Move')?.disabled).toBe(false);
	});

	it('leaves a library itself where it is', () => {
		open({ kind: 'folder', node: library });
		for (const label of ['Rename', 'Move', 'Copy', 'Delete']) expect(item(label)).toBeUndefined();
	});

	it('opens the dialogs for a helper', () => {
		const askToDelete = vi.spyOn(studio, 'askToDeleteItem').mockResolvedValue();
		open(ITEMS.helper);
		for (const label of ['Open in Editor', 'Copy Path']) expect(item(label), label).toBeDefined();
		item('Move')!.click();
		expect(studio.moveTarget).toMatchObject({
			kind: 'helper',
			relPath: 'helpers/screws.py',
			currentParent: 'helpers',
		});
		item('Rename')!.click();
		expect(onRenameItem).toHaveBeenCalledWith(expect.objectContaining({ relPath: 'helpers/screws.py' }));
		item('Copy')!.click();
		expect(onCopyItem).toHaveBeenCalledWith(ITEMS.helper);
		item('Delete')!.click();
		expect(askToDelete).toHaveBeenCalledWith('lib', 'helper', 'helpers/screws.py');
	});
});
