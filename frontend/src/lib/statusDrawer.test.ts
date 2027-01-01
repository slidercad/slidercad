import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import { ApiRequestError } from './api';
import { OUTPUT_PAUSE_MS } from './buildOutput';
import { statusDrawer } from './statusDrawer.svelte';
import { studio } from './studioState.svelte';
import { makeDetail, makeModel, mockApi } from './testing/studio';
import type { RenderResponse } from './types';

const DRAWERS = ['errorOpen', 'warningOpen', 'buildOpen'] as const;
const open = () => DRAWERS.filter((drawer) => statusDrawer[drawer]);

describe('statusDrawer', () => {
	beforeEach(() => {
		for (const drawer of DRAWERS) statusDrawer[drawer] = false;
	});

	it('closes the open drawer when another one opens', () => {
		for (const drawer of DRAWERS) {
			statusDrawer[drawer] = true;
			expect(open()).toEqual([drawer]);
		}
	});

	it('leaves the open drawer alone when another one closes', () => {
		statusDrawer.buildOpen = true;
		statusDrawer.errorOpen = false;
		statusDrawer.warningOpen = false;
		expect(open()).toEqual(['buildOpen']);
		statusDrawer.buildOpen = false;
		expect(open()).toEqual([]);
	});

	it('folds the output again once the details close, and not between builds', () => {
		statusDrawer.buildOpen = true;
		statusDrawer.outputOpen = true;
		studio.buildStartedAt = 1;
		studio.buildStartedAt = null;
		expect(statusDrawer.outputOpen).toBe(true);
		statusDrawer.errorOpen = false;
		expect(statusDrawer.outputOpen).toBe(true);
		statusDrawer.buildOpen = false;
		expect(statusDrawer.outputOpen).toBe(false);
	});

	describe('of a model that prints', () => {
		const never = () => new Promise<never>(() => {});
		const edit = (width: number) => studio.updateParam('width', width, 'immediate');
		const built = (output: string) => mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: {}, output });

		beforeEach(async () => {
			mockApi.getModel.mockResolvedValue(makeDetail(makeModel('lib/box'), 20));
			built('box of 20');
			await studio.selectModel('lib/box');
			mockApi.renderModel.mockImplementation(never);
		});

		afterEach(() => {
			studio.clearActiveModel();
			mockApi.renderModel.mockReset();
			mockApi.getBuildOutput.mockReset();
			mockApi.cancelRender.mockReset();
			vi.useRealTimers();
		});

		it('are there from the first build on', async () => {
			expect(statusDrawer.build).toMatchObject({ title: 'Last build', output: 'box of 20' });
			studio.clearActiveModel();
			expect(statusDrawer.build).toBeNull();
			void studio.selectModel('lib/box');
			await vi.waitFor(() => expect(statusDrawer.build).toMatchObject({ title: 'Building', output: '' }));
		});

		it('have nothing of the build before once the next starts, also when its output cannot be had', async () => {
			vi.useFakeTimers();
			mockApi.getBuildOutput.mockRejectedValue(new Error('offline'));
			edit(30);
			const stop = studio.followOutput()!;
			const building = { title: 'Building', output: '' };
			expect(statusDrawer.build).toMatchObject(building);
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS * 3);
			expect(mockApi.getBuildOutput.mock.calls.length).toBeGreaterThan(1);
			expect(statusDrawer.build).toMatchObject(building);
			stop();
		});

		it('have nothing of a failed build once the next starts', async () => {
			mockApi.renderModel.mockRejectedValueOnce(
				new ApiRequestError('too wide', 422, 'model_build_error', '', '', undefined, 'box of 30'),
			);
			edit(30);
			await vi.waitFor(() => expect(statusDrawer.errorOutput).toBe('box of 30'));
			edit(40);
			expect(statusDrawer.errorOutput).toBeUndefined();
			expect(statusDrawer.build).toMatchObject({ title: 'Building', output: '' });
		});

		describe('whose build ends while a slider is dragged on', () => {
			/** Builds 30 and drags on to 31 before that ends, which the caller does with what this returns. */
			const dragOn = () => {
				let end!: { resolve: (built: RenderResponse) => void; reject: (err: unknown) => void };
				mockApi.renderModel.mockReturnValueOnce(new Promise((resolve, reject) => (end = { resolve, reject })));
				edit(30);
				studio.updateParam('width', 31, 'preview');
				return end;
			};
			const failed = (output: string) =>
				new ApiRequestError('too wide', 422, 'model_build_error', '', '', undefined, output);
			const ended = () => vi.waitFor(() => expect(studio.rendering).toBe(false));

			it.each(['built', 'failed'])('have nothing of the build before once it has %s', async (outcome) => {
				const end = dragOn();
				const builds = mockApi.renderModel.mock.calls.length;
				if (outcome === 'built') end.resolve({ ok: true, shapes: { id: '/box' }, output: 'box of 30' });
				else end.reject(failed('box of 30'));
				await ended();
				expect(statusDrawer.build?.output).toBeUndefined();
				expect(statusDrawer.errorOutput).toBeUndefined();
				expect(mockApi.renderModel).toHaveBeenCalledTimes(builds);

				studio.updateParam('width', 20, 'preview');
				expect(statusDrawer.build).toMatchObject({ title: 'Last build', output: 'box of 20' });
				expect(mockApi.renderModel).toHaveBeenCalledTimes(builds);
			});

			it('have nothing of a failed build before either', async () => {
				mockApi.renderModel.mockRejectedValueOnce(failed('box of 25'));
				edit(25);
				await vi.waitFor(() => expect(statusDrawer.errorOutput).toBe('box of 25'));
				const end = dragOn();
				const builds = mockApi.renderModel.mock.calls.length;
				end.resolve({ ok: true, shapes: { id: '/box' }, output: 'box of 30' });
				await ended();
				expect(statusDrawer.errorOutput).toBeUndefined();
				expect(statusDrawer.build?.output).toBeUndefined();
				expect(mockApi.renderModel).toHaveBeenCalledTimes(builds);
			});
		});

		it('have what a cancelled build printed, until the values change', async () => {
			edit(30);
			mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: 'box of 30' });
			await studio.cancelActiveBuild();
			expect(statusDrawer.build).toMatchObject({ title: 'Build cancelled', output: 'box of 30' });
			studio.updateParam('width', 31, 'preview');
			expect(statusDrawer.build).toBeNull();
			edit(31);
			expect(statusDrawer.build).toMatchObject({ title: 'Building', output: '' });
			edit(20);
			expect(statusDrawer.build).toMatchObject({ title: 'Last build', output: 'box of 20' });
		});
	});
});
