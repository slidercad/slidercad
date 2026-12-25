import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from './api';
import { BUILT_IN_LAYOUTS, DEFAULT_ARRANGEMENT } from './layout';
import { layouts } from './layouts.svelte';
import { studio } from './studioState.svelte';
import { workspaceLayout } from './workspaceLayout.svelte';

vi.mock('./api', () => ({ saveLayouts: vi.fn() }));
const saveLayouts = vi.mocked(api.saveLayouts);

describe('saved layouts', () => {
	const names = () => layouts.saved.map((layout) => layout.name);

	beforeEach(() => {
		saveLayouts.mockReset();
		saveLayouts.mockResolvedValue();
		studio.config = { ...studio.config, layouts: [] };
		workspaceLayout.width = 1600;
		workspaceLayout.height = 900;
		layouts.pick({ name: 'Left and Right', arrangement: DEFAULT_ARRANGEMENT });
	});

	it('put the panes back as they were saved, with their sizes and what was collapsed', async () => {
		workspaceLayout.startColumnResize('left', 0)(70);
		workspaceLayout.collapse(['params']);
		await layouts.save('Mine');
		expect(layouts.inUse?.name).toBe('Mine');

		layouts.pick(BUILT_IN_LAYOUTS[0]);
		expect(workspaceLayout.isCollapsed('params')).toBe(false);
		expect(layouts.inUse).toBe(BUILT_IN_LAYOUTS[0]);
		layouts.pick(layouts.saved[0]);
		expect(workspaceLayout.isCollapsed('params')).toBe(true);
		expect(workspaceLayout.arrangement.left[0].width).toBe(350);
		// The built-in one has the panes in the same places, but is not the one picked.
		expect(layouts.inUse?.name).toBe('Mine');
	});

	it('are updated under the same name, whatever its case', async () => {
		await layouts.save('Mine');
		await layouts.save('Other');
		workspaceLayout.move(['readme'], { place: 'below', pane: 'explorer' });
		expect(layouts.inUse?.name).not.toBe('Other');
		expect(layouts.lastSaved?.name).toBe('Other');
		await layouts.save('mine');
		expect(names()).toEqual(['mine', 'Other']);
		expect(layouts.saved[0].arrangement.left[0].slots).toHaveLength(2);
	});

	it('are renamed and deleted', async () => {
		await layouts.save('Mine');
		await layouts.rename('Mine', 'Wide');
		expect(names()).toEqual(['Wide']);
		expect(layouts.inUse?.name).toBe('Wide');
		await layouts.delete('Wide');
		expect(saveLayouts).toHaveBeenLastCalledWith([]);
		expect(names()).toEqual([]);
		expect(layouts.inUse?.name).toBe('Left and Right');
	});

	it('stay as they were when they cannot be saved', async () => {
		await layouts.save('Mine');
		saveLayouts.mockRejectedValue(new Error('disk full'));
		await expect(layouts.delete('Mine')).rejects.toThrow('disk full');
		expect(names()).toEqual(['Mine']);
	});

	it('that cannot be read are left out of the menu, but kept', async () => {
		const unreadable = { name: 'From elsewhere', arrangement: { left: [], right: [] } };
		studio.config = { ...studio.config, layouts: [unreadable] };
		expect(names()).toEqual([]);
		await layouts.save('Mine');
		expect(names()).toEqual(['Mine']);
		expect(saveLayouts.mock.lastCall![0][0]).toEqual(unreadable);
	});

	it('are told from each other by what is collapsed, when the panes are in the same places', async () => {
		workspaceLayout.collapse(['params']);
		await layouts.save('No parameters');
		layouts.pick(BUILT_IN_LAYOUTS[0]);
		expect(layouts.inUse).toBe(BUILT_IN_LAYOUTS[0]);
		workspaceLayout.collapse(['params']);
		expect(layouts.inUse?.name).toBe('No parameters');
	});

	it('that share a name in a hand-edited config are listed once, and nameless ones not at all', () => {
		const layout = (name: string) => ({ name, arrangement: DEFAULT_ARRANGEMENT });
		studio.config = { ...studio.config, layouts: [layout('Mine'), layout('Mine'), layout('mine'), layout('')] };
		expect(names()).toEqual(['Mine']);
	});

	it('cannot take the name of one the desktop app has of its own', () => {
		expect(layouts.isBuiltIn('left stack and  wide right')).toBe(true);
	});
});
