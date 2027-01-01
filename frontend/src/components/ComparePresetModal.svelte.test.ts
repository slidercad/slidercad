import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

// happy-dom cannot parse a table row outside a table, which is how Svelte makes them.
const table = vi.hoisted((): { props?: { rows: ParamDiffRow[] } } => ({}));
vi.mock('./ParamDiffTable.svelte', () => ({
	default: (_anchor: unknown, props: { rows: ParamDiffRow[] }) => void (table.props = props),
}));

import type { ParamDiffRow } from '../lib/paramDiff';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi, supportDialogs } from '../lib/testing/studio';
import type { Preset } from '../lib/types';
import ComparePresetModal from './ComparePresetModal.svelte';

describe('ComparePresetModal', () => {
	let modal: Record<string, unknown>;
	const rows = () => table.props?.rows.map(({ path, before, after }) => `${path} ${before} → ${after}`);
	const choices = () => [...document.querySelectorAll<HTMLButtonElement>('[aria-label="Compare with"] button')];
	const open = (isOpen: boolean) => {
		studio.comparePresetModalOpen = isOpen;
		flushSync();
	};

	beforeEach(async () => {
		vi.clearAllMocks();
		supportDialogs();
		const wide: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			params: { width: 40 },
			resolved_params: { width: 40 },
		};
		const detail = makeDetail(makeModel('lib/box'), 20, 'wide');
		mockApi.getModel.mockResolvedValue({ ...detail, presets: [...detail.presets, wide] });
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: {} });
		await studio.selectModel('lib/box');
		studio.updateParam('width', 45, 'preview');
		modal = mount(ComparePresetModal, { target: document.body });
	});

	afterEach(async () => {
		open(false);
		await unmount(modal);
		document.body.innerHTML = '';
		studio.clearActiveModel();
	});

	it('compares with the selected preset each time it opens, and with Base when asked', () => {
		open(true);
		expect(choices().map((button) => button.textContent!.trim())).toEqual(['Wide', 'Base']);
		expect(rows()).toEqual(['width 40 → 45']);
		choices()[1].click();
		flushSync();
		expect(rows()).toEqual(['width 20 → 45']);

		open(false);
		open(true);
		expect(rows()).toEqual(['width 40 → 45']);
	});

	it('follows the values, down to none that differ', () => {
		open(true);
		expect(document.body.textContent).not.toContain('No differences');
		studio.updateParam('width', 40, 'preview');
		flushSync();
		expect(document.body.textContent).toContain('No differences');
	});

	it('has nothing to choose while Base is selected', () => {
		studio.selectPreset('base');
		studio.updateParam('width', 21, 'preview');
		open(true);
		expect(choices()).toEqual([]);
		expect(rows()).toEqual(['width 20 → 21']);
	});
});
