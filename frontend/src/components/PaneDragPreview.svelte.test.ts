import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type { PaneId } from '../lib/layout';
import { TABBED_ARRANGEMENT } from '../lib/testing/arrangements';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import PaneDragPreview from './PaneDragPreview.svelte';

const DOCK = { area: { left: -36, top: 0, width: 36, height: 901 }, icons: [], isSource: false };

let preview: Record<string, unknown>;

const dropArea = () => document.querySelector<HTMLElement>('.pane-drop-area');
const isFaded = () => dropArea()!.classList.contains('pane-drop-area--hidden');
const place = () => {
	const { left, top, width, height } = dropArea()!.style;
	return [left, top, width, height].map(parseFloat);
};

const label = () => document.querySelector('.pane-drag-label')?.textContent?.trim();

function dragTo(x: number, y: number, panes: PaneId[] = ['readme']) {
	workspaceLayout.dragTo(panes, x, y, [], DOCK);
	flushSync();
}

function endDrag(cancel: boolean) {
	workspaceLayout.endDrag(cancel);
	flushSync();
}

describe('PaneDragPreview', () => {
	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		preview = mount(PaneDragPreview, { target: document.body });
		flushSync();
	});

	afterEach(async () => {
		workspaceLayout.endDrag(true);
		await unmount(preview);
	});

	it('lights up nothing until the drag reaches a place to land, and appears there', () => {
		expect(dropArea()).toBeNull();
		dragTo(1400, 450);
		expect(label()).toBe('README');
		expect(dropArea()).toBeNull();
		dragTo(100, 850);
		expect(place()).toEqual([0, 895, 280, 6]);
		expect(isFaded()).toBe(false);
	});

	it('moves the same element from one place to the next, so that it glides', () => {
		dragTo(100, 850);
		const element = dropArea();
		for (const [x, y, landing] of [
			[100, 100, [0, 0, 280, 6]],
			[100, 450, [0, 0, 280, 901]],
			[300, 450, [281, 0, 6, 901]],
			[-10, 450, [-36, 0, 36, 901]],
		] as const) {
			dragTo(x, y);
			expect(dropArea()).toBe(element);
			expect(place()).toEqual(landing);
		}
	});

	it('lights up a bar where panes go in beside others, and all of what takes them otherwise', () => {
		const isBar = () => dropArea()!.classList.contains('pane-drop-area--bar');
		for (const [x, y, expected] of [
			[100, 100, true],
			[100, 450, false],
			[300, 450, true],
			[-10, 450, false],
			[100, 850, true],
		] as const) {
			dragTo(x, y);
			expect(isBar(), `${x}, ${y}`).toBe(expected);
		}
		// Between the tabs of another slot too.
		const tabs = [{ pane: 'params' as const, area: { left: 1292, top: 8, width: 80, height: 24 } }];
		workspaceLayout.dragTo(['explorer'], 1300, 10, tabs, DOCK);
		flushSync();
		expect(place()).toEqual([1283, 8, 6, 24]);
		expect(isBar()).toBe(true);
		dragTo(100, 850);
		// It is still one while it fades out.
		dragTo(1400, 450);
		expect(isFaded()).toBe(true);
		expect(isBar()).toBe(true);
	});

	it('says at the pointer what a drop would do', () => {
		for (const [x, y, outcome] of [
			[100, 100, 'README · Above Explorer'],
			[100, 450, 'README · Tab with Explorer'],
			[100, 850, 'README · Below Explorer'],
			[300, 450, 'README · New column'],
			[-10, 450, 'README · Collapse'],
			[1400, 450, 'README'],
		] as const) {
			dragTo(x, y);
			expect(label(), `${x}, ${y}`).toBe(outcome);
		}
		dragTo(100, 850, ['params', 'readme']);
		expect(label()).toBe('Parameters and README · Below Explorer');
	});

	it('names a slot with tabs by the one in front, or by another when that is dragged out from there', () => {
		workspaceLayout.show('params');
		dragTo(1400, 450, ['explorer']);
		expect(label()).toBe('Explorer · Tab with Parameters');
		dragTo(1400, 850, ['params']);
		expect(label()).toBe('Parameters · Below README');
	});

	it('fades out where it was while a drop would do nothing, and comes back', () => {
		dragTo(100, 850);
		const element = dropArea();
		dragTo(1400, 450);
		expect(dropArea()).toBe(element);
		expect(isFaded()).toBe(true);
		expect(place()).toEqual([0, 895, 280, 6]);
		dragTo(100, 100);
		expect(dropArea()).toBe(element);
		expect(isFaded()).toBe(false);
	});

	it.each([
		{ how: 'dropped', cancel: false },
		{ how: 'cancelled', cancel: true },
	])('is gone once the drag is $how, and forgets where it was', ({ cancel }) => {
		dragTo(100, 850);
		endDrag(cancel);
		expect(dropArea()).toBeNull();
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		dragTo(1400, 450);
		expect(dropArea()).toBeNull();
	});
});
