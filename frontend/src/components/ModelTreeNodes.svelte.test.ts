import { flushSync, mount, unmount } from 'svelte';
import { afterEach, describe, expect, it } from 'vitest';
import type { TreeNode } from '../lib/modelTree';
import type { ModelInfo, PresetSummary } from '../lib/types';
import ModelTreeNodes from './ModelTreeNodes.svelte';

// The model opens with another preset, so no row here has the Preferred pin.
const model = { id: 'lib/box', library_id: 'lib', name: 'Box', preferred_preset: 'other' } as ModelInfo;

let instance: Record<string, unknown> | undefined;

/** The status icons on the row of one preset. */
function iconsOf(preset: Partial<PresetSummary>) {
	const summary: PresetSummary = { key: 'wide', label: 'Wide', source: 'library', ...preset };
	const nodes: TreeNode[] = [{ kind: 'preset', key: `lib/box#${summary.key}`, model, preset: summary }];
	instance = mount(ModelTreeNodes, { target: document.body, props: { nodes } });
	flushSync();
	return [...document.querySelectorAll('[role="img"]')].map((icon) => ({
		label: icon.getAttribute('aria-label'),
		tooltip: icon.parentElement?.getAttribute('title'),
		tone: [...icon.classList].find((name) => name.startsWith('row-icon--')),
	}));
}

describe('ModelTreeNodes preset icons', () => {
	afterEach(() => {
		if (instance) unmount(instance);
		instance = undefined;
		document.body.innerHTML = '';
	});

	it('marks a user preset quietly', () => {
		const text = 'User preset';
		expect(iconsOf({ source: 'user' })).toEqual([{ label: text, tooltip: text, tone: 'row-icon--muted' }]);
	});

	it.each(['wide', 'base'])('marks a modified %s preset quietly as a library preset', (key) => {
		const text = 'Library preset has user modifications';
		expect(iconsOf({ key, user_layer: true })).toEqual([{ label: text, tooltip: text, tone: 'row-icon--muted' }]);
	});

	it('leaves an unmodified library preset unmarked', () => {
		expect(iconsOf({})).toEqual([]);
	});
});
