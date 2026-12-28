import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi } from '../lib/testing/studio';
import ExportModal from './ExportModal.svelte';

const LAYOUTS = [
	{ key: 'print_flat', label: '3D print', description: 'On the bed.', arrange: true },
	{ key: 'mill_back', label: 'Mill, side 2', description: '', arrange: false },
	{ key: 'broken', label: 'Broken', description: '', arrange: true },
];
const PARTS: Record<string, string[]> = { '': ['Jaw', 'Lug'], print_flat: ['Jaw', 'Lug', 'Pin'], mill_back: ['Jaw'] };
const STEMS: Record<string, string> = { '': 'clamp_assembled', print_flat: 'clamp', mill_back: 'clamp_mill_back' };

describe('ExportModal', () => {
	let modal: Record<string, unknown> | undefined;

	const text = () => document.body.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll('button')].find((each) => each.textContent?.trim() === name);
	const submit = () => document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
	const filename = () => document.querySelector<HTMLInputElement>('#export-filename-input')!;
	const group = (legend: string) =>
		[...document.querySelectorAll('fieldset')].find(
			(each) => each.querySelector('legend')?.textContent?.trim() === legend,
		);
	/** A radio button or checkbox, by the start of its label. */
	const option = (legend: string, label: string) =>
		[...(group(legend)?.querySelectorAll('label') ?? [])]
			.find((each) => each.textContent!.trim().startsWith(label))!
			.querySelector('input')!;
	const partNames = () => [...(group('Parts')?.querySelectorAll('label') ?? [])].map((e) => e.textContent!.trim());

	function click(el: HTMLElement) {
		el.click();
		flushSync();
	}

	function typeFilename(value: string) {
		filename().value = value;
		filename().dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
	}

	/** Opens a model with those layouts, then the dialog over it. */
	async function open({ layouts = LAYOUTS, layout = '' } = {}) {
		mockApi.getModel.mockResolvedValue({ ...makeDetail(makeModel('lib/clamp'), 20), layouts });
		await studio.selectModel('lib/clamp');
		if (layout) {
			studio.selectLayout(layout);
			await vi.waitFor(() => expect(studio.rendering).toBe(false));
		}
		modal = mount(ExportModal, { target: document.body });
		studio.exportModalOpen = true;
		flushSync();
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
	}

	/** Exports, and returns the format and options the server was sent. */
	async function exportNow(result: Record<string, unknown> = { ok: true, cancelled: true }) {
		mockApi.exportModel.mockClear().mockResolvedValue(result);
		click(submit());
		await vi.waitFor(() => expect(studio.exporting).toBe(false));
		flushSync();
		const [, , format, , options] = mockApi.exportModel.mock.lastCall!;
		return { format, options };
	}

	beforeEach(() => {
		HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
			this.open = true;
		};
		HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
			this.open = false;
		};
		localStorage.clear();
		studio.hasDesktop = false;
		mockApi.renderModel.mockImplementation(async (_id, _params, _signal, _preview, layout: string) => {
			if (layout === 'broken') throw new ApiRequestError('no such side', 422, '', 'tb', 'Plain words.', 'layout');
			return { ok: true, shapes: {}, parts: PARTS[layout], export_filename: STEMS[layout] };
		});
	});

	afterEach(async () => {
		studio.exportModalOpen = false;
		if (modal) await unmount(modal);
		modal = undefined;
		studio.clearActiveModel();
		document.body.innerHTML = '';
		vi.clearAllMocks();
	});

	it('starts on the first layout when the parts on screen are assembled, and says so', async () => {
		await open();
		expect(option('Export Layout', '3D print').checked).toBe(true);
		expect(text()).toContain('Using "3D print" (switched from Assembled)');
		expect(filename().value).toBe('clamp');
		expect(partNames()).toEqual(['Jaw', 'Lug', 'Pin']);
		expect((await exportNow()).options).toEqual({
			quality: 'standard',
			layout: 'print_flat',
			filename: 'clamp',
		});
		// The 3D view stays as it was.
		expect(studio.activeLayout).toBe('');
	});

	it('starts on the layout on screen, with nothing to say about it', async () => {
		await open({ layout: 'mill_back' });
		expect(option('Export Layout', 'Mill, side 2').checked).toBe(true);
		expect(text()).not.toContain('switched from');
		expect(filename().value).toBe('clamp_mill_back');
		expect(group('Parts')).toBeUndefined();
		expect(group('File Output')).toBeUndefined();
	});

	it('takes the file name and parts of another layout, but not over a typed name', async () => {
		await open();
		click(option('Export Layout', 'Assembled'));
		await vi.waitFor(() => expect(filename().value).toBe('clamp_assembled'));
		flushSync();
		expect(text()).not.toContain('switched from');
		expect(partNames()).toEqual(['Jaw', 'Lug']);
		expect((await exportNow()).options).not.toHaveProperty('layout');

		typeFilename('mine');
		click(option('Export Layout', 'Mill, side 2'));
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		expect(filename().value).toBe('mine');
		click(button('Reset')!);
		expect(filename().value).toBe('clamp_mill_back');

		// The next time it opens it has a name of its own again.
		typeFilename('mine');
		studio.exportModalOpen = false;
		flushSync();
		studio.exportModalOpen = true;
		flushSync();
		await vi.waitFor(() => expect(filename().value).toBe('clamp'));
	});

	it('shows the error of a layout that fails, until another is chosen', async () => {
		await open();
		click(option('Export Layout', 'Broken'));
		await vi.waitFor(() => expect(text()).toContain('no such side'));
		expect(text()).toContain('Export layout failed');
		expect(text()).toContain('Plain words.');
		expect(submit().disabled).toBe(true);
		expect(studio.modelFailure).toBeNull();
		click(option('Export Layout', '3D print'));
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		expect(text()).not.toContain('no such side');
	});

	it('ignores the answer for a layout that is no longer chosen', async () => {
		await open();
		let finish!: (build: unknown) => void;
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
		click(option('Export Layout', 'Mill, side 2'));
		expect(submit().disabled).toBe(true);
		const signal = mockApi.renderModel.mock.lastCall![2] as AbortSignal;
		click(option('Export Layout', '3D print'));
		expect(signal.aborted).toBe(true);
		finish({ ok: true, parts: ['Late'], export_filename: 'late' });
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		flushSync();
		expect(filename().value).toBe('clamp');
		expect(partNames()).toEqual(['Jaw', 'Lug', 'Pin']);
	});

	it('moves on when the file loses the chosen layout while the dialog is open', async () => {
		await open({ layout: 'mill_back' });
		mockApi.listModels.mockResolvedValue({ ok: true, models: [makeModel('lib/clamp')] });
		mockApi.getModel.mockResolvedValue({
			...makeDetail(makeModel('lib/clamp'), 20),
			layouts: LAYOUTS.slice(0, 1),
		});
		studio.config = { ...studio.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		await studio.handleFileChanged('');
		await vi.waitFor(() => expect(filename().value).toBe('clamp'));
		flushSync();
		expect(option('Export Layout', '3D print').checked).toBe(true);
	});

	it('exports only the parts that are ticked, and needs one', async () => {
		// Also for a model without layouts.
		await open({ layouts: [] });
		expect(group('Export Layout')).toBeUndefined();
		expect(text()).toContain('2 of 2 selected');
		expect((await exportNow()).options).not.toHaveProperty('parts');

		click(option('Parts', 'Jaw'));
		expect(text()).toContain('1 of 2 selected');
		expect((await exportNow()).options).toMatchObject({ parts: ['Lug'] });

		click(button('Select all')!);
		click(button('Select none')!);
		expect(text()).toContain('Select at least one part to export.');
		expect(submit().disabled).toBe(true);
		click(button('Select all')!);
		expect(submit().disabled).toBe(false);
	});

	it('exports one file per part to a folder on the desktop', async () => {
		studio.hasDesktop = true;
		await open();
		click(option('File Output', 'One file per part'));
		expect(text()).toContain('_{part}.stl');
		expect(text()).toContain('folder dialog');
		const files = ['jaw', 'lug'].map((part) => ({ part, path: `/out/clamp_${part}.stl`, size: 10 }));
		const { options } = await exportNow({ ok: true, cancelled: false, output_dir: '/out', files });
		expect(options).toMatchObject({ separate_files: true, filename: 'clamp' });
		expect(text()).toContain('Exported 2 files to /out');
		expect(text()).toContain('clamp_jaw.stl');
		expect(text()).toContain('clamp_lug.stl');
		expect(button('Reveal in File Manager')).toBeDefined();
		expect(button('Open in Slicer')).toBeUndefined();

		click(option('File Output', 'One file'));
		await exportNow({ ok: true, cancelled: false, path: '/out/clamp.stl', size: 2048 });
		expect(text()).toContain('clamp.stl (2 KB)');
		expect(button('Open in Slicer')).toBeDefined();
	});

	it('exports one file per part as a zip from a server', async () => {
		await open();
		click(option('File Output', 'One file per part'));
		expect(text()).toContain('.zip');
		const { options } = await exportNow({ ok: true, cancelled: false, path: 'clamp.zip', size: 4096 });
		expect(options).toMatchObject({ separate_files: true });
		expect(text()).toContain('clamp.zip (4 KB)');
		expect(button('Reveal in File Manager')).toBeUndefined();
	});

	it('never calls an export layout just a layout, which is an arrangement of panes', async () => {
		await open();
		const labels = [...document.querySelectorAll('legend, label, button, h2, [aria-label]')].map(
			(el) => el.getAttribute('aria-label') ?? el.textContent!.trim(),
		);
		expect(labels).toContain('Export Layout');
		expect(labels).not.toContain('Layout');
	});
});
