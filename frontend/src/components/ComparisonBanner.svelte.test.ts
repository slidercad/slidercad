import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ComparisonResponse } from '../lib/types';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { comparison } from '../lib/comparisonState.svelte';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, makeViewport, mockApi } from '../lib/testing/studio';
import ComparisonBanner from './ComparisonBanner.svelte';

describe('ComparisonBanner', () => {
	let mounted: Record<string, unknown>;
	const box = makeModel('lib/box');
	const shapes = { id: '/box', parts: [{ id: '/box/lid', name: 'lid', mesh: 'a', shape: {} }] };
	const text = () => document.body.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll('button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		)!;
	const pressed = () =>
		['Before', 'Both', 'Now'].filter((name) => button(name).getAttribute('aria-pressed') === 'true');
	const settle = async () => {
		await new Promise((resolve) => setTimeout(resolve));
		flushSync();
	};

	beforeEach(async () => {
		vi.clearAllMocks();
		studio.attachViewport(makeViewport());
		mockApi.getModel.mockResolvedValue(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes });
		mockApi.renderComparison.mockResolvedValue({ ok: true, shapes });
		await studio.selectModel('lib/box');
		mounted = mount(ComparisonBanner, { target: document.body });
		flushSync();
	});

	afterEach(async () => {
		studio.clearActiveModel();
		studio.attachViewport(null);
		await unmount(mounted);
		await settle();
	});

	it('is there only for a comparison, and goes from progress to the choice of what to show', async () => {
		expect(text().trim()).toBe('');
		let ready!: (answer: ComparisonResponse) => void;
		mockApi.startComparison.mockReturnValue(new Promise((resolve) => (ready = resolve)));
		void comparison.start('lib/box');
		await settle();
		expect(text()).toContain('Compared with the last commit');
		expect(text()).toContain('Getting the last commit ready');
		expect(button('Before').disabled).toBe(true);

		const commit = { sha: 'abc', short_sha: 'abc1234', subject: 'Widen the lid' };
		ready({ ok: true, commit, detail: makeDetail(box, 40) });
		await settle();
		expect(document.querySelector('[title="Widen the lid"]')!.textContent).toBe('abc1234');
		expect(text()).toContain('The shape is the same as in the last commit');
		expect(pressed()).toEqual(['Both']);
		button('Before').click();
		flushSync();
		expect(pressed()).toEqual(['Before']);

		button('Close the comparison').click();
		flushSync();
		expect(text().trim()).toBe('');
	});

	it('has nothing to choose from while the model itself does not build, and says why', async () => {
		const commit = { sha: 'abc', short_sha: 'abc1234', subject: 'Widen the lid' };
		mockApi.startComparison.mockResolvedValue({ ok: true, commit, detail: makeDetail(box, 40) });
		mockApi.renderModel.mockResolvedValue({ ok: false, error: 'ValueError: too thin' });
		await studio.triggerRender(false, true);
		await comparison.start('lib/box');
		await settle();
		expect(text()).toContain('The model does not build as it is now');
		expect(['Before', 'Both', 'Now'].map((name) => button(name).disabled)).toEqual([true, true, true]);

		mockApi.renderModel.mockResolvedValue({ ok: true, shapes });
		await studio.triggerRender(false, true);
		await settle();
		expect(text()).not.toContain('does not build');
		button('Before').click();
		flushSync();
		expect(pressed()).toEqual(['Before']);
	});

	it('says what went wrong, with the details folded away', async () => {
		mockApi.startComparison.mockRejectedValue(
			new ApiRequestError('It does not load: KeyError', 422, 'compared_model_error', 'Traceback (most recent)'),
		);
		void comparison.start('lib/box');
		await settle();
		expect(document.querySelector('[role="status"]')!.textContent).toContain('It does not load: KeyError');
		expect(document.querySelector('details')!.textContent).toContain('Traceback (most recent)');
		expect(document.querySelector('.loading')).toBeNull();
	});
});
